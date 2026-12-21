package gateway

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"

	"github.com/miekg/dns"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

type capacityDNSResolver struct {
	started  chan struct{}
	release  chan struct{}
	canceled chan error
	calls    atomic.Int32
	active   atomic.Int32
}

func (r *capacityDNSResolver) LookupIP(
	ctx context.Context,
	_ string,
	host string,
) ([]net.IP, error) {
	r.calls.Add(1)
	r.active.Add(1)

	defer r.active.Add(-1)

	if host == "hold.example.test." {
		select {
		case r.started <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}

		select {
		case <-r.release:
		case <-ctx.Done():
			r.canceled <- ctx.Err()
			return nil, ctx.Err()
		}
	}

	return []net.IP{net.IPv4(192, 0, 2, 42)}, nil
}

func TestIntegratedSharedDNSLookupCapacity(t *testing.T) {
	limit := config.ResourceLimit(1)

	resources, err := (config.ResourceConfig{
		DNS: config.DNSResourceConfig{
			MaxConcurrentLookups: &limit,
		},
	}).Compile()
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(
		t.Context(),
		20*time.Second,
	)
	defer cancel()

	host, hostEndpoint := newTestIPv4Stack(
		t, [4]byte{192, 168, 127, 1},
	)

	client, clientEndpoint := newTestIPv4Stack(
		t, [4]byte{192, 168, 127, 2},
	)

	var workers sync.WaitGroup

	workers.Add(2)

	go func() {
		defer workers.Done()
		transferTestPackets(ctx, hostEndpoint, clientEndpoint)
	}()

	go func() {
		defer workers.Done()
		transferTestPackets(ctx, clientEndpoint, hostEndpoint)
	}()

	t.Cleanup(func() {
		cancel()
		workers.Wait()
	})

	resolver := &capacityDNSResolver{
		started:  make(chan struct{}, 1),
		release:  make(chan struct{}, 1),
		canceled: make(chan error, 1),
	}

	r := &Runtime{
		lifecycle:        lifecycle.New(ctx),
		stack:            host,
		logger:           slog.New(slog.DiscardHandler),
		dnsResolver:      resolver,
		resourceSettings: resources,
	}

	shutdownComplete := false

	shutdown := func() error {
		// The channel-based test fixture owns stack destruction.
		// Runtime shutdown owns service cancellation and worker drain.
		r.stack = nil
		return r.Shutdown(nil)
	}

	t.Cleanup(func() {
		if !shutdownComplete {
			if err := shutdown(); err != nil {
				t.Errorf("DNS runtime cleanup: %v", err)
			}
		}
	})

	if err := r.startDNS(); err != nil {
		t.Fatal(err)
	}

	address := virtualAddress(53)

	tcpConn, err := gonet.DialContextTCP(
		ctx,
		client,
		address,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = tcpConn.Close()
	})

	udpConn, err := gonet.DialUDP(
		client,
		nil,
		&address,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = udpConn.Close()
	})

	deadline, _ := ctx.Deadline()

	if err := tcpConn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	if err := udpConn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	tcpDNS := &dns.Conn{Conn: tcpConn}
	udpDNS := &dns.Conn{Conn: udpConn}

	send := func(conn *dns.Conn, name string) *dns.Msg {
		t.Helper()

		request := new(dns.Msg)
		request.SetQuestion(name, dns.TypeA)

		if err := conn.WriteMsg(request); err != nil {
			t.Fatal(err)
		}

		return request
	}

	receive := func(
		conn *dns.Conn,
		request *dns.Msg,
		expectedCode int,
		expectedAddress net.IP,
	) {
		t.Helper()

		response, err := conn.ReadMsg()
		if err != nil {
			t.Fatal(err)
		}

		if response.Id != request.Id ||
			!response.Response ||
			response.Rcode != expectedCode {
			t.Fatalf(
				"unexpected DNS response: %v",
				response,
			)
		}

		if expectedAddress == nil {
			if len(response.Answer) != 0 {
				t.Fatal("unexpected DNS answer")
			}

			return
		}

		if len(response.Answer) != 1 {
			t.Fatal("expected one DNS answer")
		}

		record, ok := response.Answer[0].(*dns.A)
		if !ok || !record.A.Equal(expectedAddress) {
			t.Fatal("unexpected DNS answer address")
		}
	}

	waitStarted := func() {
		t.Helper()

		select {
		case <-resolver.started:
		case <-ctx.Done():
			t.Fatal("resolver did not start")
		}
	}

	localIP := net.ParseIP(gatewayIP)
	externalIP := net.IPv4(192, 0, 2, 42)

	// Readiness and transport verification.
	receive(
		tcpDNS,
		send(tcpDNS, dnsName),
		dns.RcodeSuccess,
		localIP,
	)

	receive(
		udpDNS,
		send(udpDNS, dnsName),
		dns.RcodeSuccess,
		localIP,
	)

	// An admitted UDP lookup consumes the shared budget.
	pendingUDP := send(udpDNS, "hold.example.test.")
	waitStarted()

	receive(
		tcpDNS,
		send(tcpDNS, "other.example.test."),
		dns.RcodeServerFailure,
		nil,
	)

	if resolver.calls.Load() != 1 {
		t.Fatal("TCP saturation reached the resolver")
	}

	receive(
		tcpDNS,
		send(tcpDNS, dnsName),
		dns.RcodeSuccess,
		localIP,
	)

	t.Log("PASS: UDP lookup saturates shared TCP lookup capacity")

	resolver.release <- struct{}{}

	receive(
		udpDNS,
		pendingUDP,
		dns.RcodeSuccess,
		externalIP,
	)

	// An admitted TCP lookup consumes the same budget.
	pendingTCP := send(tcpDNS, "hold.example.test.")
	waitStarted()

	receive(
		udpDNS,
		send(udpDNS, "other.example.test."),
		dns.RcodeServerFailure,
		nil,
	)

	if resolver.calls.Load() != 2 {
		t.Fatal("UDP saturation reached the resolver")
	}

	receive(
		udpDNS,
		send(udpDNS, dnsName),
		dns.RcodeSuccess,
		localIP,
	)

	t.Log("PASS: TCP lookup saturates shared UDP lookup capacity")

	resolver.release <- struct{}{}

	receive(
		tcpDNS,
		pendingTCP,
		dns.RcodeSuccess,
		externalIP,
	)

	receive(
		udpDNS,
		send(udpDNS, "other.example.test."),
		dns.RcodeSuccess,
		externalIP,
	)

	if resolver.calls.Load() != 3 ||
		resolver.active.Load() != 0 {
		t.Fatal("lookup capacity did not recover")
	}

	t.Log("PASS: Shared DNS lookup capacity recovered")

	if r.lifecycle.Context().Err() != nil {
		t.Fatal("DNS saturation stopped the runtime")
	}

	// Leave one resolver invocation active during shutdown.
	send(udpDNS, "hold.example.test.")
	waitStarted()

	if err := shutdown(); err != nil {
		t.Fatal(err)
	}

	shutdownComplete = true

	select {
	case err := <-resolver.canceled:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected resolver termination: %v", err)
		}
	default:
		t.Fatal("missing resolver cancellation evidence")
	}

	if resolver.calls.Load() != 4 ||
		resolver.active.Load() != 0 {
		t.Fatal("remaining resolver activity")
	}

	if r.lifecycle.Active() != 0 {
		t.Fatal("remaining runtime handlers")
	}

	t.Log("PASS: Active DNS lookup canceled and drained during shutdown")
}
