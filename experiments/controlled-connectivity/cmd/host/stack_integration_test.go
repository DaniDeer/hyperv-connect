package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"controlled-connectivity/internal/lifecycle"
	"controlled-connectivity/internal/policy"
	"controlled-connectivity/internal/relay"
	"controlled-connectivity/internal/transport"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
)

type labTCPTransport struct {
	*transport.Direct
	expected netip.AddrPort
	target   netip.AddrPort
}

func (t *labTCPTransport) ConnectTCP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.Connection, error) {
	if destination != t.expected {
		return nil, fmt.Errorf(
			"unexpected lab destination: %s",
			destination,
		)
	}

	if !t.target.IsValid() || !t.target.Addr().IsLoopback() {
		return nil, fmt.Errorf(
			"invalid lab transport target: %s",
			t.target,
		)
	}

	return t.Direct.ConnectTCP(ctx, t.target)
}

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

	registerTCPHandler(
		hostStack,
		runtime,
		p,
		forwardingLocalEcho,
		nil,
	)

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
	defer conn.Close()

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
		deniedConn.Close()
		t.Fatal("unauthorized connection accepted")
	}

	if ctx.Err() != nil {
		t.Fatal("policy rejection was not immediate")
	}
}

func newTestIPv4Stack(
	t *testing.T,
	ip [4]byte,
) (*stack.Stack, *channel.Endpoint) {
	t.Helper()

	endpoint := channel.New(256, 1500, "")

	s := stack.New(stack.Options{
		NetworkProtocols: []stack.NetworkProtocolFactory{
			ipv4.NewProtocol,
		},
		TransportProtocols: []stack.TransportProtocolFactory{
			tcp.NewProtocol,
		},
	})

	t.Cleanup(func() {
		s.Destroy()
		endpoint.Close()
	})

	if err := s.CreateNIC(1, endpoint); err != nil {
		t.Fatalf("create NIC: %v", err)
	}

	if err := s.AddProtocolAddress(
		1,
		tcpip.ProtocolAddress{
			Protocol: ipv4.ProtocolNumber,
			AddressWithPrefix: tcpip.AddrFrom4(ip).
				WithPrefix(),
		},
		stack.AddressProperties{},
	); err != nil {
		t.Fatalf("add address: %v", err)
	}

	network, err := tcpip.NewSubnet(
		tcpip.AddrFrom4([4]byte{192, 0, 2, 0}),
		tcpip.MaskFromBytes(
			[]byte{255, 255, 255, 0},
		),
	)
	if err != nil {
		t.Fatalf("create subnet: %v", err)
	}

	s.SetRouteTable([]tcpip.Route{
		{
			Destination: network,
			NIC:         1,
		},
	})

	return s, endpoint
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
	defer listener.Close()

	serverDone := make(chan error, 1)

	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverDone <- err
			return
		}
		defer conn.Close()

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

	registerTCPHandler(
		hostStack,
		runtime,
		p,
		forwardingExternalTest,
		provider,
	)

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
	defer conn.Close()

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
		deniedConn.Close()
		t.Fatal("unauthorized connection accepted")
	}

	if ctx.Err() != nil {
		t.Fatal("policy rejection timed out")
	}
}

func transferTestPackets(
	ctx context.Context,
	src, dst *channel.Endpoint,
) {
	for {
		packet := src.ReadContext(ctx)
		if packet == nil {
			return
		}

		inbound := stack.NewPacketBuffer(
			stack.PacketBufferOptions{
				Payload: packet.ToBuffer(),
			},
		)

		packet.DecRef()

		dst.InjectInbound(
			ipv4.ProtocolNumber,
			inbound,
		)

		inbound.DecRef()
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
	defer listener.Close()

	serverDone := make(chan error, 1)

	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverDone <- err
			return
		}
		defer conn.Close()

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

	registerTCPHandler(
		hostStack,
		runtime,
		p,
		forwardingExternalTest,
		provider,
	)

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
	defer conn.Close()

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
		deniedConn.Close()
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

	r, initErr := newNetworkRuntime(
		ctx,
		p,
		forwardingExternalTest,
		provider,
	)

	left, right := net.Pipe()
	defer right.Close()
	defer left.Close()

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
