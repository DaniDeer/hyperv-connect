package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/relay"
	"github.com/DaniDeer/hyperv-connect/internal/transport"
)

type labTCPTransport struct {
	*transport.Direct
	expected netip.AddrPort
	target   netip.AddrPort
	attempts atomic.Uint64
}

func (t *labTCPTransport) ConnectTCP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.Connection, error) {
	t.attempts.Add(1)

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

// labUDPTransport maps one explicitly authorized test
// destination to a native loopback UDP server.
//
// This adapter is test-only and never connects to arbitrary
// destinations.
type labUDPTransport struct {
	*transport.Combo

	expected netip.AddrPort
	target   netip.AddrPort
	attempts atomic.Uint64
}

func (t *labUDPTransport) ConnectUDP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.DatagramConnection, error) {
	t.attempts.Add(1)

	if destination != t.expected {
		return nil, fmt.Errorf(
			"unexpected lab UDP destination: %s",
			destination,
		)
	}

	if !t.target.IsValid() ||
		!t.target.Addr().IsLoopback() {
		return nil, fmt.Errorf(
			"invalid lab UDP target",
		)
	}

	return t.Combo.ConnectUDP(ctx, t.target)
}

var errSecurityProbeConnection = errors.New(
	"security probe: native connection intentionally disabled",
)

type securityTransportAttempt struct {
	protocol    string
	destination netip.AddrPort
}

// securityProbeTransport records authorization decisions
// without opening any native network sockets.
type securityProbeTransport struct {
	mu       sync.Mutex
	attempts []securityTransportAttempt
}

var _ transport.Transport = (*securityProbeTransport)(nil)

func (p *securityProbeTransport) record(
	protocol string,
	destination netip.AddrPort,
) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.attempts = append(
		p.attempts,
		securityTransportAttempt{
			protocol:    protocol,
			destination: destination,
		},
	)
}

func (p *securityProbeTransport) ConnectTCP(
	_ context.Context,
	destination netip.AddrPort,
) (relay.Connection, error) {
	p.record("tcp", destination)
	return nil, errSecurityProbeConnection
}

func (p *securityProbeTransport) ConnectUDP(
	_ context.Context,
	destination netip.AddrPort,
) (relay.DatagramConnection, error) {
	p.record("udp", destination)
	return nil, errSecurityProbeConnection
}

func (p *securityProbeTransport) snapshot() []securityTransportAttempt {
	p.mu.Lock()
	defer p.mu.Unlock()

	return append(
		[]securityTransportAttempt(nil),
		p.attempts...,
	)
}

type mockTransportSuccess struct {
	returnConn    relay.Connection
	connectCalled bool
	connectCtx    context.Context
}

func (m *mockTransportSuccess) ConnectTCP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.Connection, error) {
	m.connectCalled = true
	m.connectCtx = ctx
	return m.returnConn, nil
}

func (m *mockTransportSuccess) ConnectUDP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.DatagramConnection, error) {
	return nil, fmt.Errorf("UDP not supported by this transport")
}

type mockTransportFailure struct {
	failureReason string
	connectCalled bool
}

func (m *mockTransportFailure) ConnectTCP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.Connection, error) {
	m.connectCalled = true
	return nil, fmt.Errorf("connection failed: %s", m.failureReason)
}

func (m *mockTransportFailure) ConnectUDP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.DatagramConnection, error) {
	return nil, fmt.Errorf("UDP not supported by this transport")
}

type mockConnection struct {
	name     string
	closed   bool
	readErr  error
	writeErr error
}

func (m *mockConnection) Read(p []byte) (int, error) {
	if m.readErr != nil {
		return 0, m.readErr
	}
	// Return EOF to signal end of stream
	return 0, io.EOF
}

func (m *mockConnection) Write(p []byte) (int, error) {
	if m.writeErr != nil {
		return 0, m.writeErr
	}
	return len(p), nil
}

func (m *mockConnection) Close() error {
	m.closed = true
	return nil
}

func (m *mockConnection) LocalAddr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(192, 168, 127, 1), Port: 9000}
}

func (m *mockConnection) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(192, 168, 1, 1), Port: 443}
}

func (m *mockConnection) SetDeadline(t time.Time) error {
	return nil
}

func (m *mockConnection) SetReadDeadline(t time.Time) error {
	return nil
}

func (m *mockConnection) SetWriteDeadline(t time.Time) error {
	return nil
}

func (m *mockConnection) CloseWrite() error {
	return nil
}

// forwardingHostFixture owns reusable host-side loopback
// servers and native transport adapters independently of
// the lifetime of an individual network runtime.
type forwardingHostFixture struct {
	destination netip.AddrPort
	policy      policy.Policy
	provider    *transport.Combo
	tcpProvider *labTCPTransport
	udpProvider *labUDPTransport
}

func newForwardingHostFixture(
	t *testing.T,
) *forwardingHostFixture {
	t.Helper()

	destination := netip.MustParseAddrPort(
		"198.51.100.10:9443",
	)

	p, err := policy.NewWithTCPAndUDP(
		destination.String(),
	)
	if err != nil {
		t.Fatal(err)
	}

	// All native traffic remains on isolated loopback sockets.
	tcpListener, err := net.Listen(
		"tcp4",
		"127.0.0.1:0",
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tcpListener.Close() })

	udpListener, err := net.ListenUDP(
		"udp4",
		&net.UDPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = udpListener.Close() })

	serverCtx, stopServers := context.WithCancel(
		context.Background(),
	)

	var serverWorkers sync.WaitGroup
	var tcpWorkers sync.WaitGroup

	serverWorkers.Add(2)

	go func() {
		defer serverWorkers.Done()

		for {
			conn, err := tcpListener.Accept()
			if err != nil {
				return
			}

			tcpWorkers.Add(1)

			go func(conn net.Conn) {
				defer tcpWorkers.Done()
				defer testutil.CloseResource(t, conn)

				stop := context.AfterFunc(
					serverCtx,
					func() { _ = conn.Close() },
				)
				defer stop()

				_, _ = io.Copy(conn, conn)
			}(conn)
		}
	}()

	go func() {
		defer serverWorkers.Done()

		buffer := make([]byte, 65535)

		for {
			n, peer, err :=
				udpListener.ReadFromUDP(buffer)

			if err != nil {
				return
			}

			if _, err := udpListener.WriteToUDP(
				buffer[:n],
				peer,
			); err != nil {
				return
			}
		}
	}()

	t.Cleanup(func() {
		stopServers()

		_ = tcpListener.Close()
		_ = udpListener.Close()

		serverWorkers.Wait()
		tcpWorkers.Wait()
	})

	direct, err := transport.NewDirect(
		transport.NewConfig(),
	)
	if err != nil {
		t.Fatal(err)
	}

	native, err := transport.NewExternalTransport()
	if err != nil {
		t.Fatal(err)
	}

	tcpProvider := &labTCPTransport{
		Direct:   direct,
		expected: destination,
		target:   tcpListener.Addr().(*net.TCPAddr).AddrPort(),
	}

	udpProvider := &labUDPTransport{
		Combo:    native,
		expected: destination,
		target:   udpListener.LocalAddr().(*net.UDPAddr).AddrPort(),
	}

	provider, err := transport.NewCombo(
		tcpProvider,
		udpProvider,
	)
	if err != nil {
		t.Fatal(err)
	}

	return &forwardingHostFixture{
		destination: destination,
		policy:      p,
		provider:    provider,
		tcpProvider: tcpProvider,
		udpProvider: udpProvider,
	}
}
