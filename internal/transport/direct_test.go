package transport

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"
)

// defaultConfig returns a valid default transport configuration for testing.
func defaultConfig() *Config {
	return &Config{
		ConnectTimeout: 5 * time.Second,
	}
}

func TestDirectTransportValidConnection(t *testing.T) {
	// Setup: Create a simple TCP echo server
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("setup: listen failed: %v", err)
	}
	defer testutil.CloseResource(t, listener)

	// Extract the actual address the server is listening on
	addr := listener.Addr().(*net.TCPAddr)
	destination := netip.AddrPortFrom(
		netip.AddrFrom4([4]byte{127, 0, 0, 1}),
		testutil.CheckedUint16(t, addr.Port),
	)

	// Channel to signal successful connection acceptance
	connected := make(chan bool)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer testutil.CloseResource(t, conn)
		connected <- true
	}()

	// Test: Connect to the server
	transport, err := NewDirect(defaultConfig())
	if err != nil {
		t.Fatalf("setup: transport creation failed: %v", err)
	}

	ctx := context.Background()
	conn, err := transport.ConnectTCP(ctx, destination)
	if err != nil {
		t.Fatalf("connect failed: %v", err)
	}
	defer testutil.CloseResource(t, conn)

	// Verify connection is established
	if conn == nil {
		t.Fatal("expected connection, got nil")
	}

	// Verify server accepted the connection
	select {
	case <-connected:
		// Success
	case <-time.After(100 * time.Millisecond):
		t.Fatal("server did not accept connection")
	}

	// Verify connection implements CloseWrite (required by relay)
	if err := conn.CloseWrite(); err != nil {
		t.Fatalf("close write failed: %v", err)
	}
}

func TestDirectTransportContextCancellation(t *testing.T) {
	// Create a transport
	transport, err := NewDirect(defaultConfig())
	if err != nil {
		t.Fatalf("setup: transport creation failed: %v", err)
	}

	// Test: Cancelled context should return immediately
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel before attempting connection

	destination := netip.MustParseAddrPort("192.0.2.10:443")
	conn, err := transport.ConnectTCP(ctx, destination)

	if err == nil {
		testutil.CloseResource(t, conn)
		t.Fatal("expected error from cancelled context")
	}

	// Check that it's a context-related error
	if errors.Is(err, context.Canceled) {
		return
	}

	// Also accept wrapped context errors
	if err.Error() == "context error: context canceled" {
		return
	}

	t.Fatalf("expected context error, got %v", err)
}

func TestDirectTransportContextDeadline(t *testing.T) {
	transport, err := NewDirect(defaultConfig())
	if err != nil {
		t.Fatalf("setup: transport creation failed: %v", err)
	}

	// Test: Deadline exceeded should return error
	ctx, cancel := context.WithDeadline(
		context.Background(),
		time.Now().Add(-1*time.Second), // Already expired
	)
	defer cancel()

	destination := netip.MustParseAddrPort("192.0.2.10:443")
	conn, err := transport.ConnectTCP(ctx, destination)

	if err == nil {
		testutil.CloseResource(t, conn)
		t.Fatal("expected error from expired deadline")
	}

	// Check that it's a deadline-related error
	if errors.Is(err, context.DeadlineExceeded) {
		return
	}

	// Also accept wrapped deadline errors
	if err.Error() == "context error: context deadline exceeded" {
		return
	}

	t.Fatalf("expected deadline error, got %v", err)
}

func TestDirectTransportConnectionTimeout(t *testing.T) {
	transport, err := NewDirect(defaultConfig())
	if err != nil {
		t.Fatalf("setup: transport creation failed: %v", err)
	}

	// Test: Connect to unreachable address should timeout
	// 192.0.2.0/24 is TEST-NET-1 (documentation addresses, unreachable)
	destination := netip.MustParseAddrPort("192.0.2.1:443")

	ctx, cancel := context.WithTimeout(
		context.Background(),
		100*time.Millisecond,
	)
	defer cancel()

	conn, err := transport.ConnectTCP(ctx, destination)

	if err == nil {
		testutil.CloseResource(t, conn)
		t.Fatal("expected connection error")
	}

	// Should timeout rather than succeed
	if errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected cancellation: %v", err)
	}
}

func TestDirectTransportInvalidDestination(t *testing.T) {
	transport, err := NewDirect(defaultConfig())
	if err != nil {
		t.Fatalf("setup: transport creation failed: %v", err)
	}

	tests := []struct {
		name        string
		destination netip.AddrPort
	}{
		{
			name:        "invalid address",
			destination: netip.AddrPort{}, // Zero value is invalid
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			conn, err := transport.ConnectTCP(ctx, tt.destination)

			if err == nil {
				testutil.CloseResource(t, conn)
				t.Fatal("expected error for invalid destination")
			}
		})
	}
}

func TestDirectTransportResourceCleanup(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("setup: listen failed: %v", err)
	}
	defer testutil.CloseResource(t, listener)

	addr := listener.Addr().(*net.TCPAddr)
	destination := netip.AddrPortFrom(
		netip.AddrFrom4([4]byte{127, 0, 0, 1}),
		testutil.CheckedUint16(t, addr.Port),
	)

	// Don't accept the connection - let transport timeout
	go func() {
		// Simulate server that accepts but doesn't respond
		conn, _ := listener.Accept()
		if conn != nil {
			defer testutil.CloseResource(t, conn)
			time.Sleep(1 * time.Second)
		}
	}()

	transport, err := NewDirect(defaultConfig())
	if err != nil {
		t.Fatalf("setup: transport creation failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		100*time.Millisecond,
	)
	defer cancel()

	conn, err := transport.ConnectTCP(ctx, destination)

	if err != nil {
		if conn != nil {
			testutil.CloseResource(t, conn)
			t.Fatal("connection returned together with a dial error")
		}

		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("unexpected connection failure: %v", err)
		}

		return
	}

	if conn == nil {
		t.Fatal("successful connection returned no resource")
	}

	if err := conn.Close(); err != nil {
		t.Fatalf("close failed: %v", err)
	}
}

func TestDirectTransportCloseWrite(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("setup: listen failed: %v", err)
	}
	defer testutil.CloseResource(t, listener)

	addr := listener.Addr().(*net.TCPAddr)
	destination := netip.AddrPortFrom(
		netip.AddrFrom4([4]byte{127, 0, 0, 1}),
		testutil.CheckedUint16(t, addr.Port),
	)

	go func() {
		conn, _ := listener.Accept()
		if conn != nil {
			defer testutil.CloseResource(t, conn)
			time.Sleep(1 * time.Second)
		}
	}()

	transport, err := NewDirect(defaultConfig())
	if err != nil {
		t.Fatalf("setup: transport creation failed: %v", err)
	}

	ctx := context.Background()
	conn, err := transport.ConnectTCP(ctx, destination)
	if err != nil {
		t.Fatalf("connect failed: %v", err)
	}
	defer testutil.CloseResource(t, conn)

	// Test: CloseWrite should succeed (required by relay)
	if err := conn.CloseWrite(); err != nil {
		t.Fatalf("close write failed: %v", err)
	}

	// Verify second close is handled gracefully
	if err := conn.CloseWrite(); err != nil {
		// Second close might fail, but shouldn't panic
		t.Logf("second close write: %v (expected)", err)
	}
}

func TestDirectTransportMultipleConnections(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("setup: listen failed: %v", err)
	}
	defer testutil.CloseResource(t, listener)

	addr := listener.Addr().(*net.TCPAddr)
	destination := netip.AddrPortFrom(
		netip.AddrFrom4([4]byte{127, 0, 0, 1}),
		testutil.CheckedUint16(t, addr.Port),
	)

	// Accept multiple connections
	done := make(chan bool)
	go func() {
		for i := 0; i < 3; i++ {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer testutil.CloseResource(t, c)
				time.Sleep(100 * time.Millisecond)
			}(conn)
		}
		done <- true
	}()

	transport, err := NewDirect(defaultConfig())
	if err != nil {
		t.Fatalf("setup: transport creation failed: %v", err)
	}

	// Create multiple concurrent connections
	conns := make([]interface {
		net.Conn
		CloseWrite() error
	}, 3)

	for i := 0; i < 3; i++ {
		ctx := context.Background()
		conn, err := transport.ConnectTCP(ctx, destination)
		if err != nil {
			t.Fatalf("connect %d failed: %v", i, err)
		}
		conns[i] = conn
	}

	// Cleanup
	for i, conn := range conns {
		if conn != nil {
			if err := conn.Close(); err != nil {
				t.Logf("close connection %d failed: %v", i, err)
			}
		}
	}

	// Wait for server
	<-done
}

func TestDirectTCPRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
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

	provider, err := NewDirect(NewConfig())
	if err != nil {
		t.Fatal(err)
	}

	destination := netip.MustParseAddrPort(
		listener.Addr().String(),
	)

	conn, err := provider.ConnectTCP(ctx, destination)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, conn)

	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	payload := []byte("hyperv-connect-tcp-integration")

	if _, err := conn.Write(payload); err != nil {
		t.Fatal(err)
	}

	if err := conn.CloseWrite(); err != nil {
		t.Fatal(err)
	}

	response, err := io.ReadAll(conn)
	if err != nil {
		t.Fatal(err)
	}

	if string(response) != string(payload) {
		t.Fatalf("unexpected response: %q", response)
	}

	select {
	case err := <-serverDone:
		if err != nil {
			t.Fatal(err)
		}

	case <-ctx.Done():
		t.Fatal("TCP server did not terminate")
	}
}
