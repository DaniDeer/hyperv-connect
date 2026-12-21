package gateway

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

// dnsFailureListener exposes the real service accept boundary
// without changing the underlying gVisor listener behavior.
type dnsFailureListener struct {
	net.Listener

	entered chan struct{}
	once    sync.Once
}

func (l *dnsFailureListener) Accept() (net.Conn, error) {
	l.once.Do(func() {
		close(l.entered)
	})

	return l.Listener.Accept()
}

func TestRuntimeActualDNSServiceFailure(t *testing.T) {
	host, _ := newTestIPv4Stack(
		t,
		[4]byte{192, 0, 2, 1},
	)

	listener, err := gonet.ListenTCP(
		host,
		tcpip.FullAddress{
			NIC: 1,
			Addr: tcpip.AddrFrom4(
				[4]byte{192, 0, 2, 1},
			),
			Port: 53,
		},
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatal(err)
	}

	tracked := &dnsFailureListener{
		Listener: listener,
		entered:  make(chan struct{}),
	}

	sink := &flowLogSink{}

	r := &Runtime{
		lifecycle: lifecycle.New(t.Context()),
		logger: slog.New(
			slog.NewJSONHandler(sink, nil),
		),
	}

	shutdownComplete := false

	t.Cleanup(func() {
		if !shutdownComplete {
			if err := r.Shutdown(nil); err != nil {
				t.Errorf("runtime cleanup: %v", err)
			}
		}

		_ = listener.Close()
	})

	server := &dns.Server{
		Listener: tracked,
		Handler: dns.HandlerFunc(
			func(w dns.ResponseWriter, req *dns.Msg) {
				response := new(dns.Msg)
				response.SetReply(req)
				_ = w.WriteMsg(response)
			},
		),
	}

	r.startDNSServer(
		"tcp",
		server,
		func() {
			_ = listener.Close()
		},
	)

	select {
	case <-tracked.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("DNS server did not enter accept phase")
	}

	if r.lifecycle.Context().Err() != nil {
		t.Fatal("runtime stopped before injected service failure")
	}

	t.Log("PASS: Actual DNS service reached running state")

	// Force the real serving loop to terminate without
	// requesting a runtime shutdown first.
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	select {
	case <-r.lifecycle.Context().Done():
	case <-time.After(5 * time.Second):
		t.Fatal("actual DNS service failure did not cancel runtime")
	}

	if cause := context.Cause(
		r.lifecycle.Context(),
	); !errors.Is(cause, ErrRuntimeServiceFailure) {
		t.Fatalf("unexpected runtime failure cause: %v", cause)
	}

	if t.Context().Err() != nil {
		t.Fatal("service failure affected parent lifecycle")
	}

	t.Log("PASS: Actual DNS failure propagated to runtime")

	if err := r.Shutdown(nil); err != nil {
		t.Fatal(err)
	}

	shutdownComplete = true

	raw := sink.snapshot()

	if !bytes.Contains(
		raw,
		[]byte(`"msg":"service.failed"`),
	) {
		t.Fatal("missing actual DNS service failure event")
	}

	if !bytes.Contains(
		raw,
		[]byte(`"service.kind":"dns"`),
	) {
		t.Fatal("missing DNS service identity")
	}

	if !bytes.Contains(
		raw,
		[]byte(`"msg":"runtime.stopped"`),
	) {
		t.Fatal("missing successful runtime cleanup evidence")
	}

	if r.lifecycle.Active() != 0 {
		t.Fatal("remaining runtime handlers")
	}

	t.Log("PASS: Actual failed DNS service cleaned up")
}
