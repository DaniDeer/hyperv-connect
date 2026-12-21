package gateway

import (
	"context"
	"io"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/observability"

	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/transport"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

func TestTCPForwarderIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	hostStack, hostEndpoint := newTestIPv4Stack(
		t,
		[4]byte{192, 0, 2, 1},
	)

	clientStack, clientEndpoint := newTestIPv4Stack(
		t,
		[4]byte{192, 0, 2, 2},
	)

	var workers sync.WaitGroup

	workers.Add(2)

	go func() {
		defer workers.Done()
		transferTestPackets(
			ctx,
			clientEndpoint,
			hostEndpoint,
		)
	}()

	go func() {
		defer workers.Done()
		transferTestPackets(
			ctx,
			hostEndpoint,
			clientEndpoint,
		)
	}()

	runtime := lifecycle.New(ctx)

	defer func() {
		runtime.Stop()
		cancel()
		workers.Wait()

		waitCtx, waitCancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer waitCancel()

		if err := runtime.Wait(waitCtx); err != nil {
			t.Errorf("runtime cleanup failed: %v", err)
		}

		if active := runtime.Active(); active != 0 {
			t.Errorf("remaining active handlers: %d", active)
		}
	}()

	p, err := policy.New("192.0.2.1:9443")
	if err != nil {
		t.Fatal(err)
	}

	telemetry := observability.New(
		observability.Providers{
			Logger: newFlowLoggingFixture(
				t,
				"tcp",
				"local echo test",
			),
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
		hostStack,
		runtime,
		p,
		ForwardingLocalEcho,
		nil,
		observer,
		logger,
		config.ResourceSettings{},
	); err != nil {
		t.Fatal(err)
	}

	destination := tcpip.FullAddress{
		NIC:  1,
		Addr: tcpip.AddrFrom4([4]byte{192, 0, 2, 1}),
		Port: 9443,
	}

	conn, err := gonet.DialContextTCP(
		ctx,
		clientStack,
		destination,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatalf("TCP connection failed: %v", err)
	}
	defer testutil.CloseResource(t, conn)

	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	payload := []byte("hyperv-connect-forwarder-test")

	if _, err := conn.Write(payload); err != nil {
		t.Fatal(err)
	}

	response := make([]byte, len(payload))

	if _, err := io.ReadFull(conn, response); err != nil {
		t.Fatal(err)
	}

	if string(response) != string(payload) {
		t.Fatalf(
			"payload mismatch: got %q, want %q",
			response,
			payload,
		)
	}

	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}

	// Verify that an unauthorized port is rejected.
	destination.Port = 9444

	deniedConn, err := gonet.DialContextTCP(
		ctx,
		clientStack,
		destination,
		ipv4.ProtocolNumber,
	)

	if err == nil {
		testutil.CloseResource(t, deniedConn)
		t.Fatal("unauthorized connection accepted")
	}

	if ctx.Err() != nil {
		t.Fatal("policy rejection was not immediate")
	}
}

func TestExternalTCPExtendedSessionIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	listener, err := net.Listen(
		"tcp4",
		"127.0.0.1:0",
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, listener)

	serverDone := make(chan error, 1)

	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverDone <- err
			return
		}
		defer testutil.CloseResource(t, conn)

		deadline, _ := ctx.Deadline()
		if err := conn.SetDeadline(deadline); err != nil {
			serverDone <- err
			return
		}

		_, err = io.Copy(conn, conn)
		serverDone <- err
	}()

	hostStack, hostEndpoint := newTestIPv4Stack(
		t,
		[4]byte{192, 0, 2, 1},
	)

	clientStack, clientEndpoint := newTestIPv4Stack(
		t,
		[4]byte{192, 0, 2, 2},
	)

	var workers sync.WaitGroup

	workers.Add(2)

	go func() {
		defer workers.Done()
		transferTestPackets(
			ctx,
			clientEndpoint,
			hostEndpoint,
		)
	}()

	go func() {
		defer workers.Done()
		transferTestPackets(
			ctx,
			hostEndpoint,
			clientEndpoint,
		)
	}()

	runtime := lifecycle.New(ctx)

	defer func() {
		runtime.Stop()
		cancel()
		workers.Wait()

		waitCtx, waitCancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer waitCancel()

		if err := runtime.Wait(waitCtx); err != nil {
			t.Errorf("runtime cleanup failed: %v", err)
		}

		if active := runtime.Active(); active != 0 {
			t.Errorf("remaining active handlers: %d", active)
		}
	}()

	expected := netip.MustParseAddrPort(
		"192.0.2.1:9443",
	)

	p, err := policy.New(expected.String())
	if err != nil {
		t.Fatal(err)
	}

	direct, err := transport.NewDirect(
		transport.NewConfig(),
	)
	if err != nil {
		t.Fatal(err)
	}

	provider := &labTCPTransport{
		Direct:   direct,
		expected: expected,
		target: netip.MustParseAddrPort(
			listener.Addr().String(),
		),
	}

	telemetry := observability.New(
		observability.Providers{
			Logger: newFlowLoggingFixture(
				t,
				"tcp",
				"authorized external test",
			),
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
		hostStack,
		runtime,
		p,
		ForwardingExternalTest,
		provider,
		observer,
		logger,
		config.ResourceSettings{},
	); err != nil {
		t.Fatal(err)
	}

	destination := tcpip.FullAddress{
		NIC:  1,
		Addr: tcpip.AddrFrom4([4]byte{192, 0, 2, 1}),
		Port: 9443,
	}

	conn, err := gonet.DialContextTCP(
		ctx,
		clientStack,
		destination,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatalf("TCP connection failed: %v", err)
	}
	defer testutil.CloseResource(t, conn)

	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	payload := []byte(
		"hyperv-connect-external-relay-integration",
	)

	started := time.Now()

	const transfers = 12

	for i := 0; i < transfers; i++ {
		if _, err := conn.Write(payload); err != nil {
			t.Fatalf("transfer %d write: %v", i, err)
		}

		response := make([]byte, len(payload))

		if _, err := io.ReadFull(conn, response); err != nil {
			t.Fatalf("transfer %d read: %v", i, err)
		}

		if string(response) != string(payload) {
			t.Fatalf(
				"transfer %d payload mismatch: got %q",
				i,
				response,
			)
		}

		if i < transfers-1 {
			time.Sleep(time.Second)
		}
	}

	elapsed := time.Since(started)

	if elapsed <= testTimeout {
		t.Fatalf("session duration too short: %s", elapsed)
	}

	t.Logf(
		"TCP session remained active for %s",
		elapsed,
	)

	if err := conn.CloseWrite(); err != nil {
		t.Fatal(err)
	}

	remaining, err := io.ReadAll(conn)
	if err != nil {
		t.Fatal(err)
	}

	if len(remaining) != 0 {
		t.Fatalf("unexpected trailing data: %q", remaining)
	}

	select {
	case err := <-serverDone:
		if err != nil {
			t.Fatal(err)
		}

	case <-ctx.Done():
		t.Fatal("native TCP server did not terminate")
	}

	destination.Port = 9444

	deniedConn, err := gonet.DialContextTCP(
		ctx,
		clientStack,
		destination,
		ipv4.ProtocolNumber,
	)

	if err == nil {
		testutil.CloseResource(t, deniedConn)
		t.Fatal("unauthorized connection accepted")
	}

	if ctx.Err() != nil {
		t.Fatal("policy rejection timed out")
	}
}
