package gateway

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/transport"

	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"
	"github.com/DaniDeer/hyperv-connect/internal/observability"
	"github.com/DaniDeer/hyperv-connect/internal/policy"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

func TestUDPForwarderIdleExpiration(t *testing.T) {
	const idleTimeout = 500 * time.Millisecond
	const activityInterval = 100 * time.Millisecond
	const exchanges = 10

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	destination := netip.MustParseAddrPort(
		"198.51.100.10:9443",
	)

	p, err := policy.NewWithUDP(
		"",
		destination.String(),
	)
	if err != nil {
		t.Fatal(err)
	}

	listener, err := net.ListenUDP(
		"udp4",
		&net.UDPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	var serverWorkers sync.WaitGroup

	serverWorkers.Add(1)

	go func() {
		defer serverWorkers.Done()

		buffer := make([]byte, 65535)

		for {
			n, peer, err := listener.ReadFromUDP(buffer)
			if err != nil {
				return
			}

			if _, err := listener.WriteToUDP(
				buffer[:n],
				peer,
			); err != nil {
				return
			}
		}
	}()

	defer func() {
		_ = listener.Close()
		serverWorkers.Wait()
	}()

	native, err := transport.NewExternalTransport()
	if err != nil {
		t.Fatal(err)
	}

	provider := &labUDPTransport{
		Combo:    native,
		expected: destination,
		target:   listener.LocalAddr().(*net.UDPAddr).AddrPort(),
	}

	hostStack, hostEndpoint := newTestIPv4Stack(
		t,
		[4]byte{192, 0, 2, 1},
	)

	clientStack, clientEndpoint := newTestIPv4Stack(
		t,
		[4]byte{192, 0, 2, 2},
	)

	if err := configureGateway(hostStack); err != nil {
		t.Fatal(err)
	}

	clientStack.SetRouteTable([]tcpip.Route{
		{
			Destination: header.IPv4EmptySubnet,
			NIC:         1,
		},
	})

	r := &Runtime{
		lifecycle: lifecycle.New(ctx),
	}

	r.telemetry = observability.NewLocal(
		testutil.NewEnabledDiscardLogger(),
	)

	var workers sync.WaitGroup

	defer func() {
		r.lifecycle.Stop()
		cancel()
		workers.Wait()

		waitCtx, waitCancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer waitCancel()

		if err := r.lifecycle.Wait(waitCtx); err != nil {
			t.Errorf("handler drain: %v", err)
			return
		}

		if err := r.shutdownObservability(); err != nil {
			t.Errorf("observability shutdown: %v", err)
		}
	}()

	if err := r.initializeObservability(); err != nil {
		t.Fatal(err)
	}

	if err := registerUDPHandlerWithIdleTimeout(
		hostStack,
		r.lifecycle,
		p,
		ForwardingExternalTest,
		provider,
		r.flowObserver,
		r.udpAudit,
		idleTimeout,
		config.ResourceSettings{},
	); err != nil {
		t.Fatal(err)
	}

	workers.Add(2)

	go func() {
		defer workers.Done()
		transferTestPackets(ctx, clientEndpoint, hostEndpoint)
	}()

	go func() {
		defer workers.Done()
		transferTestPackets(ctx, hostEndpoint, clientEndpoint)
	}()

	address := tcpip.FullAddress{
		NIC: 1,
		Addr: tcpip.AddrFrom4(
			destination.Addr().As4(),
		),
		Port: destination.Port(),
	}

	conn, err := gonet.DialUDP(
		clientStack,
		nil,
		&address,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, conn)

	deadline, _ := ctx.Deadline()

	if err := conn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	metric := func(name, attribute, value string) int64 {
		return capacityMetric(
			t, ctx, r,
			"hyperv_connect.flow."+name,
			"udp",
			attribute,
			value,
		)
	}

	buffer := make([]byte, 4096)

	started := time.Now()

	for i := 0; i < exchanges; i++ {
		n, err := conn.Write([]byte{})
		if err != nil {
			t.Fatalf("empty datagram %d write: %v", i, err)
		}

		if n != 0 {
			t.Fatal("unexpected empty datagram size")
		}

		n, err = conn.Read(buffer)
		if err != nil {
			t.Fatalf("empty datagram %d read: %v", i, err)
		}

		if n != 0 {
			t.Fatal("unexpected UDP echo payload")
		}

		if provider.attempts.Load() != 1 {
			t.Fatal("active UDP flow was recreated")
		}

		// The initial synchronous dispatch may still own its handler
		// while the asynchronous UDP flow is already exchanging data.
		// Both handlers belong to the same admitted flow.
		if active := r.lifecycle.Active(); active < 1 || active > 2 {
			t.Fatalf("unexpected active UDP handler count: %d", active)
		}

		if metric("active", "", "") != 1 {
			t.Fatal("incorrect active UDP metric")
		}

		if metric("completed", "", "") != 0 {
			t.Fatal("UDP flow completed during activity")
		}

		timer := time.NewTimer(activityInterval)

		select {
		case <-ctx.Done():
			timer.Stop()
			t.Fatal(ctx.Err())

		case <-timer.C:
		}
	}

	elapsed := time.Since(started)

	if elapsed <= idleTimeout {
		t.Fatal("activity did not exceed initial idle timeout")
	}

	t.Logf(
		"PASS: Empty datagrams sustained one UDP flow for %s",
		elapsed,
	)

	waitForCapacityCondition(
		t,
		ctx,
		"UDP idle expiration and resource release",
		func() bool {
			return r.lifecycle.Active() == 0 &&
				metric("active", "", "") == 0 &&
				metric("completed", "outcome", "idle_timeout") == 1
		},
	)

	if provider.attempts.Load() != 1 {
		t.Fatal("unexpected native transport recreation")
	}

	expected := []struct {
		name      string
		attribute string
		value     string
		want      int64
	}{
		{"requests", "", "", 1},
		{"rejections", "", "", 0},
		{"active", "", "", 0},
		{"completed", "", "", 1},
		{"completed", "outcome", "idle_timeout", 1},
		{"completed", "outcome", "cancelled", 0},
		{"completed", "outcome", "relay_error", 0},
		{"datagrams", "direction", "inbound", exchanges},
		{"datagrams", "direction", "outbound", exchanges},
		{"bytes", "", "", 0},
	}

	for _, item := range expected {
		if got := metric(
			item.name,
			item.attribute,
			item.value,
		); got != item.want {
			t.Fatalf(
				"%s %s=%s: got %d, want %d",
				item.name,
				item.attribute,
				item.value,
				got,
				item.want,
			)
		}
	}

	if r.lifecycle.Context().Err() != nil {
		t.Fatal("runtime stopped during UDP idle expiration")
	}

	t.Log("PASS: UDP idle expiration")
	t.Log("PASS: Automatic handler and session release")
	t.Log("PASS: Idle timeout without runtime cancellation")
	t.Log("PASS: Correct empty datagram accounting")
	t.Log("PASS: Consistent idle timeout outcome")
}
