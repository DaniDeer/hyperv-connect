package gateway

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/observability"

	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/transport"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
)

func TestIPv4StackInitialization(t *testing.T) {
	const testNIC tcpip.NICID = 1

	endpoint := channel.New(256, 1500, "")
	defer endpoint.Close()

	s := stack.New(stack.Options{
		NetworkProtocols: []stack.NetworkProtocolFactory{
			ipv4.NewProtocol,
		},
		TransportProtocols: []stack.TransportProtocolFactory{
			tcp.NewProtocol,
		},
	})
	defer s.Destroy()

	if err := s.CreateNIC(testNIC, endpoint); err != nil {
		t.Fatalf("create test NIC: %v", err)
	}

	address := tcpip.AddrFrom4(
		[4]byte{192, 0, 2, 1},
	)

	if err := s.AddProtocolAddress(
		testNIC,
		tcpip.ProtocolAddress{
			Protocol:          ipv4.ProtocolNumber,
			AddressWithPrefix: address.WithPrefix(),
		},
		stack.AddressProperties{},
	); err != nil {
		t.Fatalf("add IPv4 address: %v", err)
	}

	network, err := tcpip.NewSubnet(
		tcpip.AddrFrom4([4]byte{192, 0, 2, 0}),
		tcpip.MaskFromBytes([]byte{255, 255, 255, 0}),
	)
	if err != nil {
		t.Fatalf("create test subnet: %v", err)
	}

	s.SetRouteTable([]tcpip.Route{
		{
			Destination: network,
			NIC:         testNIC,
		},
	})

	routes := s.GetRouteTable()

	if len(routes) != 1 {
		t.Fatalf("expected one route, got %d", len(routes))
	}

	if routes[0].NIC != testNIC {
		t.Fatal("unexpected route NIC")
	}

	if routes[0].Destination != network {
		t.Fatal("unexpected route destination")
	}
}

func TestGenericIPv4GatewayIntegration(t *testing.T) {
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

	if err := configureGateway(hostStack); err != nil {
		t.Fatal(err)
	}

	clientStack, clientEndpoint := newTestIPv4Stack(
		t,
		[4]byte{192, 0, 2, 2},
	)

	clientStack.SetRouteTable([]tcpip.Route{
		{
			Destination: header.IPv4EmptySubnet,
			NIC:         1,
		},
	})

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
		"198.51.100.10:9443",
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
		observability.Providers{},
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
		Addr: tcpip.AddrFrom4([4]byte{198, 51, 100, 10}),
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

	const transfers = 1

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
	}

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

func TestGatewayRuntimeInitialization(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	expected := netip.MustParseAddrPort(
		"198.51.100.10:9443",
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
			"127.0.0.1:9443",
		),
	}

	r, initErr := NewRuntime(
		ctx,
		p,
		ForwardingExternalTest,
		provider,
		config.TelemetrySettings{},
		slog.New(slog.DiscardHandler),
		config.ResourceSettings{},
	)

	left, right := net.Pipe()
	defer testutil.CloseResource(t, right)
	defer testutil.CloseResource(t, left)

	if r != nil {
		defer func() {
			if err := r.Shutdown(left); err != nil {
				t.Errorf("runtime shutdown: %v", err)
			}
		}()
	}

	if initErr != nil {
		t.Fatal(initErr)
	}

	if r.stack == nil {
		t.Fatal("gateway stack not initialized")
	}

	if r.networkSwitch == nil {
		t.Fatal("network switch not initialized")
	}

	if r.lifecycle.Active() != 0 {
		t.Fatal("unexpected active handlers")
	}
}
