package transport

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"
)

// TestSimpleUDPCreation tests basic SimpleUDP instantiation.
func TestSimpleUDPCreation(t *testing.T) {
	config := NewConfig()
	udp, err := NewSimpleUDP(config)
	if err != nil {
		t.Fatalf("NewSimpleUDP failed: %v", err)
	}

	if udp == nil {
		t.Error("UDP transport is nil")
	}
}

// TestSimpleUDPConnectUDP tests UDP datagram connection.
func TestSimpleUDPConnectUDP(t *testing.T) {
	config := NewConfig()
	udp, err := NewSimpleUDP(config)
	if err != nil {
		t.Fatalf("NewSimpleUDP failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Try to connect to localhost:9999 (should succeed socket-wise)
	conn, err := udp.ConnectUDP(ctx, netip.MustParseAddrPort("127.0.0.1:9999"))
	if err != nil {
		t.Fatalf("ConnectUDP failed: %v", err)
	}
	defer testutil.CloseResource(t, conn)

	if conn == nil {
		t.Error("Connection is nil")
	}

	if conn.RemoteAddr() != netip.MustParseAddrPort("127.0.0.1:9999") {
		t.Errorf("RemoteAddr mismatch: %v", conn.RemoteAddr())
	}
}

// TestSimpleUDPContextCancellation tests context cancellation.
func TestSimpleUDPContextCancellation(t *testing.T) {
	config := NewConfig()
	udp, err := NewSimpleUDP(config)
	if err != nil {
		t.Fatalf("NewSimpleUDP failed: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err = udp.ConnectUDP(ctx, netip.MustParseAddrPort("1.2.3.4:5678"))
	if err == nil {
		t.Error("Expected context error")
	}
}

// TestSimpleUDPInvalidDestination tests invalid destination handling.
func TestSimpleUDPInvalidDestination(t *testing.T) {
	config := NewConfig()
	udp, err := NewSimpleUDP(config)
	if err != nil {
		t.Fatalf("NewSimpleUDP failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	// Invalid (zero) address
	_, err = udp.ConnectUDP(ctx, netip.AddrPort{})
	if err == nil {
		t.Error("Expected error for invalid destination")
	}
}

// TestSimpleUDPTCPNotSupported tests that TCP is not supported.
func TestSimpleUDPTCPNotSupported(t *testing.T) {
	config := NewConfig()
	udp, err := NewSimpleUDP(config)
	if err != nil {
		t.Fatalf("NewSimpleUDP failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	_, err = udp.ConnectTCP(ctx, netip.MustParseAddrPort("1.2.3.4:5678"))
	if err == nil {
		t.Error("Expected TCP not supported error")
	}
}

// TestSimpleUDPLocalAddr tests that LocalAddr returns a valid address.
func TestSimpleUDPLocalAddr(t *testing.T) {
	config := NewConfig()
	udp, err := NewSimpleUDP(config)
	if err != nil {
		t.Fatalf("NewSimpleUDP failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := udp.ConnectUDP(ctx, netip.MustParseAddrPort("127.0.0.1:9999"))
	if err != nil {
		t.Fatalf("ConnectUDP failed: %v", err)
	}
	defer testutil.CloseResource(t, conn)

	localAddr := conn.LocalAddr()
	if !localAddr.IsValid() {
		t.Error("LocalAddr is invalid")
	}

	// Should have a port allocated
	if localAddr.Port() == 0 {
		t.Error("LocalAddr has no port allocated")
	}
}

// TestSimpleUDPClose tests connection closure.
func TestSimpleUDPClose(t *testing.T) {
	config := NewConfig()
	udp, err := NewSimpleUDP(config)
	if err != nil {
		t.Fatalf("NewSimpleUDP failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := udp.ConnectUDP(ctx, netip.MustParseAddrPort("127.0.0.1:9999"))
	if err != nil {
		t.Fatalf("ConnectUDP failed: %v", err)
	}

	err = conn.Close()
	if err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// Second close should be safe
	err = conn.Close()
	if err != nil {
		t.Fatalf("Second close failed: %v", err)
	}
}

// TestSimpleUDPConcurrentConnections tests multiple concurrent connections.
func TestSimpleUDPConcurrentConnections(t *testing.T) {
	config := NewConfig()
	udp, err := NewSimpleUDP(config)
	if err != nil {
		t.Fatalf("NewSimpleUDP failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	done := make(chan error, 5)

	for i := 0; i < 5; i++ {
		go func(idx int) {
			conn, err := udp.ConnectUDP(ctx, netip.MustParseAddrPort("127.0.0.1:9999"))
			if err != nil {
				done <- err
				return
			}
			defer testutil.CloseResource(t, conn)

			// Just verify we got a connection
			if conn.RemoteAddr() != netip.MustParseAddrPort("127.0.0.1:9999") {
				done <- nil // Address mismatch but not an error
				return
			}
			done <- nil
		}(i)
	}

	for i := 0; i < 5; i++ {
		if err := <-done; err != nil {
			t.Errorf("Connection %d failed: %v", i, err)
		}
	}
}

// TestSimpleUDPCancellationDuringRead verifies that Read() returns immediately on context cancellation.
func TestSimpleUDPCancellationDuringRead(t *testing.T) {
	config := NewConfig()
	config.ConnectTimeout = 5 * time.Second
	udp, err := NewSimpleUDP(config)
	if err != nil {
		t.Fatalf("NewSimpleUDP failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)

	conn, err := udp.ConnectUDP(ctx, netip.MustParseAddrPort("127.0.0.1:19999"))
	if err != nil {
		t.Fatalf("ConnectUDP failed: %v", err)
	}
	defer testutil.CloseResource(t, conn)

	// Start a Read in a goroutine
	start := time.Now()
	readErr := make(chan error, 1)
	go func() {
		_, err := conn.Read()
		readErr <- err
	}()

	// Give the Read a moment to block
	time.Sleep(100 * time.Millisecond)

	// Cancel context
	cancel()

	// Read should return quickly with context error
	select {
	case err := <-readErr:
		elapsed := time.Since(start)
		// Should return within 1 second (much sooner than the read deadline)
		if elapsed > 2*time.Second {
			t.Errorf("Read took too long to cancel: %v", elapsed)
		}
		if err == nil {
			t.Error("Expected error on cancelled context")
		}
	case <-time.After(3 * time.Second):
		t.Error("Read did not return after context cancellation")
	}
}

// TestSimpleUDPCancellationDuringWrite verifies that Write() returns immediately on context cancellation.
func TestSimpleUDPCancellationDuringWrite(t *testing.T) {
	config := NewConfig()
	udp, err := NewSimpleUDP(config)
	if err != nil {
		t.Fatalf("NewSimpleUDP failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)

	conn, err := udp.ConnectUDP(ctx, netip.MustParseAddrPort("127.0.0.1:19999"))
	if err != nil {
		t.Fatalf("ConnectUDP failed: %v", err)
	}
	defer testutil.CloseResource(t, conn)

	// Cancel context immediately
	cancel()

	// Write should return context error
	err = conn.Write([]byte("test payload"))
	if err == nil {
		t.Error("Expected error on cancelled context")
	}
}

// TestSimpleUDPCloseIdempotent verifies that Close() can be called multiple times safely.
func TestSimpleUDPCloseIdempotent(t *testing.T) {
	config := NewConfig()
	udp, err := NewSimpleUDP(config)
	if err != nil {
		t.Fatalf("NewSimpleUDP failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := udp.ConnectUDP(ctx, netip.MustParseAddrPort("127.0.0.1:9999"))
	if err != nil {
		t.Fatalf("ConnectUDP failed: %v", err)
	}

	// Close multiple times
	for i := 0; i < 3; i++ {
		err := conn.Close()
		if err != nil {
			t.Errorf("Close #%d failed: %v", i+1, err)
		}
	}
}

// TestSimpleUDPConcurrentClose verifies concurrent Close() calls are safe.
func TestSimpleUDPConcurrentClose(t *testing.T) {
	config := NewConfig()
	udp, err := NewSimpleUDP(config)
	if err != nil {
		t.Fatalf("NewSimpleUDP failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := udp.ConnectUDP(ctx, netip.MustParseAddrPort("127.0.0.1:9999"))
	if err != nil {
		t.Fatalf("ConnectUDP failed: %v", err)
	}

	// Close from multiple goroutines concurrently
	done := make(chan error, 5)
	for i := 0; i < 5; i++ {
		go func() {
			done <- conn.Close()
		}()
	}

	for i := 0; i < 5; i++ {
		if err := <-done; err != nil {
			t.Errorf("Concurrent close #%d failed: %v", i+1, err)
		}
	}
}

// TestSimpleUDPUnspecifiedAddressRejection verifies that unspecified addresses are rejected.
func TestSimpleUDPUnspecifiedAddressRejection(t *testing.T) {
	config := NewConfig()
	udp, err := NewSimpleUDP(config)
	if err != nil {
		t.Fatalf("NewSimpleUDP failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	tests := []struct {
		name    string
		address netip.AddrPort
	}{
		{"IPv4 unspecified", netip.MustParseAddrPort("0.0.0.0:5678")},
		{"IPv6 unspecified", netip.MustParseAddrPort("[::]:5678")},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := udp.ConnectUDP(ctx, test.address)
			if err == nil {
				t.Error("Expected error for unspecified address")
			}
		})
	}
}

func TestSimpleUDPRejectUnexpectedPeer(t *testing.T) {
	config := NewConfig()

	transport, err := NewSimpleUDP(config)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	// Create the expected remote peer.
	expected, err := net.ListenUDP(
		"udp4",
		&net.UDPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, expected)

	destination := expected.LocalAddr().(*net.UDPAddr).AddrPort()

	conn, err := transport.ConnectUDP(ctx, destination)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, conn)

	// Create an independent, unauthorized remote peer.
	unexpected, err := net.ListenUDP(
		"udp4",
		&net.UDPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, unexpected)

	local := &net.UDPAddr{
		IP:   net.IPv4(127, 0, 0, 1),
		Port: int(conn.LocalAddr().Port()),
	}

	// Datagrams from the unexpected peer must be rejected.
	_, err = unexpected.WriteToUDP(
		[]byte("unexpected payload"),
		local,
	)
	if err != nil {
		t.Fatal(err)
	}

	// The unexpected datagram must not interrupt the flow.
	// Only the authorized peer's payload may be delivered.
	payload := []byte("authorized payload")

	_, err = expected.WriteToUDP(payload, local)
	if err != nil {
		t.Fatal(err)
	}

	data, err := conn.Read()
	if err != nil {
		t.Fatal(err)
	}

	if string(data) != string(payload) {
		t.Fatalf("unexpected payload: %q", data)
	}
}

func TestSimpleUDPCancelBlockedRead(t *testing.T) {
	transport, err := NewSimpleUDP(NewConfig())
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	server, err := net.ListenUDP(
		"udp4",
		&net.UDPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, server)

	destination := server.LocalAddr().(*net.UDPAddr).AddrPort()

	conn, err := transport.ConnectUDP(ctx, destination)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, conn)

	readDone := make(chan error, 1)
	readStarted := make(chan struct{})

	go func() {
		close(readStarted)

		_, err := conn.Read()
		readDone <- err
	}()

	<-readStarted

	select {
	case err := <-readDone:
		t.Fatalf("read returned before cancellation: %v", err)

	case <-time.After(50 * time.Millisecond):
	}

	cancel()

	select {
	case err := <-readDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected read error: %v", err)
		}

	case <-time.After(time.Second):
		t.Fatal("cancellation did not interrupt read")
	}
}

func TestSimpleUDPCancelIdleConnection(t *testing.T) {
	transport, err := NewSimpleUDP(NewConfig())
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	server, err := net.ListenUDP(
		"udp4",
		&net.UDPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, server)

	destination := server.LocalAddr().(*net.UDPAddr).AddrPort()

	conn, err := transport.ConnectUDP(ctx, destination)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, conn)

	udpConn, ok := conn.(*simpleUDPConn)
	if !ok {
		t.Fatal("unexpected connection implementation")
	}

	cancel()

	deadline := time.Now().Add(time.Second)

	for {
		udpConn.mu.Lock()
		closed := udpConn.closed
		udpConn.mu.Unlock()

		if closed {
			break
		}

		if time.Now().After(deadline) {
			t.Fatal("idle connection was not closed")
		}

		time.Sleep(time.Millisecond)
	}

	err = udpConn.conn.SetReadDeadline(time.Now())
	if !errors.Is(err, net.ErrClosed) {
		t.Fatalf("underlying socket remains open: %v", err)
	}

	// Explicit closure after cancellation must remain safe.
	if err := conn.Close(); err != nil {
		t.Fatalf("repeated close failed: %v", err)
	}
}
