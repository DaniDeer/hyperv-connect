package gateway

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"
	"github.com/DaniDeer/hyperv-connect/internal/observability"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

func TestIntegratedConfiguredTCPInFlightCapacity(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		15*time.Second,
	)
	defer cancel()

	maxInFlight := config.ResourceLimit(1)
	maxActive := config.ResourceLimit(2)

	resources, err := (config.ResourceConfig{
		TCP: config.TCPResourceConfig{
			MaxInFlight:       &maxInFlight,
			MaxActiveSessions: &maxActive,
		},
	}).Compile()
	if err != nil {
		t.Fatal(err)
	}

	host, hostEndpoint := newTestIPv4Stack(
		t, [4]byte{192, 0, 2, 1},
	)

	client, clientEndpoint := newTestIPv4Stack(
		t, [4]byte{192, 0, 2, 2},
	)

	overflowSYN := captureTestTCPSYN(
		t, ctx, [4]byte{192, 0, 2, 3},
	)

	runtime := lifecycle.New(ctx)

	p, err := policy.New("192.0.2.1:9443")
	if err != nil {
		t.Fatal(err)
	}

	telemetry := observability.New(
		observability.Providers{
			Logger: testutil.NewEnabledDiscardLogger(),
		},
	)

	observer, err := observability.NewFlowObserver(telemetry)
	if err != nil {
		t.Fatal(err)
	}

	logger, err := newForwarderAuditLogger(
		telemetry,
		observability.ProtocolTCP,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := registerTCPHandler(
		host,
		runtime,
		p,
		ForwardingLocalEcho,
		nil,
		observer,
		logger,
		resources,
	); err != nil {
		t.Fatal(err)
	}

	handshakePending := make(chan struct{})
	releaseHandshake := make(chan struct{})

	var releaseOnce sync.Once

	release := func() {
		releaseOnce.Do(func() {
			close(releaseHandshake)
		})
	}

	var workers sync.WaitGroup

	type dialResult struct {
		conn *gonet.TCPConn
		err  error
	}

	firstResult := make(chan dialResult, 1)

	defer func() {
		release()
		runtime.Stop()
		cancel()

		workers.Wait()

		select {
		case result := <-firstResult:
			if result.conn != nil {
				testutil.CloseResource(t, result.conn)
			}
		default:
		}

		waitCtx, waitCancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer waitCancel()

		if err := runtime.Wait(waitCtx); err != nil {
			t.Errorf("runtime cleanup: %v", err)
		}

		if runtime.Active() != 0 {
			t.Error("remaining TCP callback ownership")
		}
	}()

	workers.Add(2)

	go func() {
		defer workers.Done()

		transferTestPackets(
			ctx, clientEndpoint, hostEndpoint,
		)
	}()

	go func() {
		defer workers.Done()

		// Hold the first server response before handing it
		// to the client. The TCP handshake cannot complete
		// until this packet is delivered.
		packet := hostEndpoint.ReadContext(ctx)
		if packet == nil {
			return
		}

		defer packet.DecRef()

		close(handshakePending)

		select {
		case <-releaseHandshake:
		case <-ctx.Done():
			return
		}

		inbound := stack.NewPacketBuffer(
			stack.PacketBufferOptions{
				Payload: packet.ToBuffer(),
			},
		)

		clientEndpoint.InjectInbound(
			ipv4.ProtocolNumber,
			inbound,
		)

		inbound.DecRef()

		transferTestPackets(
			ctx, hostEndpoint, clientEndpoint,
		)
	}()

	destination := tcpip.FullAddress{
		NIC:  1,
		Addr: tcpip.AddrFrom4([4]byte{192, 0, 2, 1}),
		Port: 9443,
	}

	workers.Add(1)

	go func() {
		defer workers.Done()

		conn, err := gonet.DialContextTCP(
			ctx,
			client,
			destination,
			ipv4.ProtocolNumber,
		)

		firstResult <- dialResult{
			conn: conn,
			err:  err,
		}
	}()

	select {
	case <-handshakePending:
	case <-ctx.Done():
		t.Fatal("first TCP handshake did not reach pending state")
	}

	if runtime.Active() != 1 {
		t.Fatal("pending handshake lacks runtime ownership")
	}

	t.Log("PASS: Real pending TCP handshake accounted for")

	beforeDrops := host.Stats().
		TCP.ForwardMaxInFlightDrop.Value()

	inbound := stack.NewPacketBuffer(
		stack.PacketBufferOptions{
			Payload: overflowSYN.ToBuffer(),
		},
	)

	hostEndpoint.InjectInbound(
		ipv4.ProtocolNumber,
		inbound,
	)

	inbound.DecRef()

	waitForCapacityCondition(
		t,
		ctx,
		"configured in-flight capacity rejection",
		func() bool {
			return host.Stats().
				TCP.ForwardMaxInFlightDrop.Value() ==
				beforeDrops+1 &&
				runtime.Active() == 1
		},
	)

	t.Log("PASS: Configured TCP in-flight capacity enforced")

	release()

	var first *gonet.TCPConn

	select {
	case result := <-firstResult:
		if result.err != nil {
			t.Fatal(result.err)
		}

		first = result.conn

	case <-ctx.Done():
		t.Fatal("first TCP handshake did not complete")
	}

	defer testutil.CloseResource(t, first)

	deadline, _ := ctx.Deadline()

	verify := func(conn *gonet.TCPConn) {
		t.Helper()

		if err := conn.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}

		payload := []byte("configured TCP handshake capacity")

		n, err := conn.Write(payload)
		if err != nil {
			t.Fatal(err)
		}

		if n != len(payload) {
			t.Fatal(io.ErrShortWrite)
		}

		received := make([]byte, len(payload))

		if _, err := io.ReadFull(conn, received); err != nil {
			t.Fatal(err)
		}

		if string(received) != string(payload) {
			t.Fatal("TCP payload mismatch")
		}
	}

	verify(first)

	t.Log("PASS: Admitted handshake completed successfully")

	// Keep the first session active while establishing a
	// second session through the released in-flight slot.
	second, err := gonet.DialContextTCP(
		ctx,
		client,
		destination,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatal(err)
	}

	defer testutil.CloseResource(t, second)

	verify(second)
	verify(first)

	if runtime.Active() != 2 {
		t.Fatal("expected two independent active TCP sessions")
	}

	if runtime.Context().Err() != nil {
		t.Fatal("TCP saturation stopped the runtime")
	}

	t.Log("PASS: In-flight capacity recovered")
	t.Log("PASS: Handshake and active session limits are independent")

	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	if err := second.Close(); err != nil {
		t.Fatal(err)
	}

	waitForCapacityCondition(
		t,
		ctx,
		"complete TCP lifecycle drain",
		func() bool {
			return runtime.Active() == 0
		},
	)

	t.Log("PASS: All TCP lifecycle ownership released")
}
