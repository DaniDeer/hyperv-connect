package networkprobe

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"syscall"
	"testing"
	"time"
)

var errProbeSocketTestFailure = errors.New("test socket operation failed")

func closeProbeTestResource(t *testing.T, resource io.Closer) {
	t.Helper()

	t.Cleanup(func() {
		if err := resource.Close(); err != nil {
			t.Errorf("close test resource: %v", err)
		}
	})
}

func probeSocketTestPipe(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()

	first, second := net.Pipe()

	closeProbeTestResource(t, first)
	closeProbeTestResource(t, second)

	return first, second
}

func TestProbeSocketTimeoutContract(t *testing.T) {
	if probeSocketTimeout != 5*time.Second {
		t.Fatalf("socket timeout = %v", probeSocketTimeout)
	}
}

func TestProbeSocketDialTCP(t *testing.T) {
	var configuration net.ListenConfig

	listener, err := configuration.Listen(
		t.Context(),
		"tcp4",
		"127.0.0.1:0",
	)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, listener)

	target := netip.MustParseAddrPort(listener.Addr().String())
	source := netip.MustParseAddr("127.0.0.1")

	conn, err := dialProbe(t.Context(), "tcp4", source, target)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, conn)

	local := netip.MustParseAddrPort(conn.LocalAddr().String())
	remote := netip.MustParseAddrPort(conn.RemoteAddr().String())

	if local.Addr() != source ||
		local.Port() == 0 ||
		remote != target {
		t.Fatal("TCP socket identity mismatch")
	}
}

func TestProbeSocketDialUDP(t *testing.T) {
	var configuration net.ListenConfig

	listener, err := configuration.ListenPacket(
		t.Context(),
		"udp4",
		"127.0.0.1:0",
	)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, listener)

	target := netip.MustParseAddrPort(listener.LocalAddr().String())
	source := netip.MustParseAddr("127.0.0.1")

	conn, err := dialProbe(t.Context(), "udp4", source, target)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, conn)

	local := netip.MustParseAddrPort(conn.LocalAddr().String())
	remote := netip.MustParseAddrPort(conn.RemoteAddr().String())

	if local.Addr() != source ||
		local.Port() == 0 ||
		remote != target {
		t.Fatal("UDP socket identity mismatch")
	}
}

func TestProbeSocketDialInvalid(t *testing.T) {
	source := netip.MustParseAddr("127.0.0.1")
	target := netip.MustParseAddrPort("127.0.0.1:1")

	tests := []struct {
		network string
		source  netip.Addr
		target  netip.AddrPort
	}{
		{"", source, target},
		{"tcp", source, target},
		{"udp", source, target},
		{"tcp6", source, target},
		{"tcp4", netip.Addr{}, target},
		{"tcp4", netip.IPv6Loopback(), target},
		{"tcp4", netip.MustParseAddr("0.0.0.0"), target},
		{"udp4", netip.MustParseAddr("224.0.0.1"), target},
		{"tcp4", source, netip.AddrPort{}},
		{"udp4", source, netip.MustParseAddrPort("[::1]:53")},
		{"udp4", source, netip.MustParseAddrPort("127.0.0.1:0")},
	}

	for _, tt := range tests {
		conn, err := dialProbe(
			t.Context(),
			tt.network,
			tt.source,
			tt.target,
		)

		if conn != nil {
			closeProbeTestResource(t, conn)
			t.Error("invalid acquisition returned a connection")
		}

		if !errors.Is(err, errInvalidProbeSocket) {
			t.Errorf("invalid acquisition error: %v", err)
		}
	}
}

func TestProbeSocketDialCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	conn, err := dialProbe(
		ctx,
		"tcp4",
		netip.MustParseAddr("127.0.0.1"),
		netip.MustParseAddrPort("127.0.0.1:1"),
	)

	if conn != nil {
		closeProbeTestResource(t, conn)
		t.Fatal("cancelled acquisition returned a connection")
	}

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled acquisition: %v", err)
	}
}

func TestProbeSocketIOValid(t *testing.T) {
	conn, _ := probeSocketTestPipe(t)
	calls := 0

	err := runProbeIO(t.Context(), conn, func(actual net.Conn) error {
		calls++

		if actual != conn {
			return errProbeSocketTestFailure
		}

		return nil
	})

	if err != nil || calls != 1 {
		t.Fatalf("socket operation: calls=%d err=%v", calls, err)
	}
}

func TestProbeSocketIOOperationError(t *testing.T) {
	conn, _ := probeSocketTestPipe(t)

	for _, expected := range []error{
		errProbeSocketTestFailure,
		syscall.ECONNREFUSED,
		io.EOF,
	} {
		err := runProbeIO(
			t.Context(),
			conn,
			func(net.Conn) error {
				return expected
			},
		)

		if !errors.Is(err, expected) {
			t.Errorf("operation error %v became %v", expected, err)
		}
	}
}

func TestProbeSocketIOCancelledBeforeStart(t *testing.T) {
	conn, _ := probeSocketTestPipe(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	called := false

	err := runProbeIO(ctx, conn, func(net.Conn) error {
		called = true
		return nil
	})

	if called || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled operation: called=%t err=%v", called, err)
	}
}

func TestProbeSocketIOCancellationUnblocksRead(t *testing.T) {
	conn, _ := probeSocketTestPipe(t)

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	started := make(chan struct{})

	go func() {
		select {
		case <-started:
			cancel()
		case <-ctx.Done():
		}
	}()

	err := runProbeIO(ctx, conn, func(actual net.Conn) error {
		close(started)

		var buffer [1]byte

		_, err := actual.Read(buffer[:])

		return err
	})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("blocked read cancellation: %v", err)
	}
}

func TestProbeSocketIOParentDeadline(t *testing.T) {
	conn, _ := probeSocketTestPipe(t)

	ctx, cancel := context.WithTimeout(
		t.Context(),
		25*time.Millisecond,
	)
	defer cancel()

	err := runProbeIO(ctx, conn, func(actual net.Conn) error {
		var buffer [1]byte

		_, err := actual.Read(buffer[:])

		return err
	})

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("parent deadline: %v", err)
	}
}

func TestProbeSocketIODeadlineReset(t *testing.T) {
	conn, peer := probeSocketTestPipe(t)

	ctx, cancel := context.WithTimeout(
		t.Context(),
		25*time.Millisecond,
	)
	defer cancel()

	err := runProbeIO(ctx, conn, func(actual net.Conn) error {
		var buffer [1]byte

		_, err := actual.Read(buffer[:])

		return err
	})

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("initial operation: %v", err)
	}

	if err := peer.SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	completed := make(chan error, 1)

	go func() {
		_, err := peer.Write([]byte{0x42})
		completed <- err
	}()

	var buffer [1]byte

	if _, err := conn.Read(buffer[:]); err != nil {
		t.Fatalf("temporary deadline was not cleared: %v", err)
	}

	if err := <-completed; err != nil {
		t.Fatal(err)
	}

	if buffer[0] != 0x42 {
		t.Fatal("unexpected data after deadline reset")
	}
}

func TestProbeSocketIOInvalid(t *testing.T) {
	conn, _ := probeSocketTestPipe(t)

	if err := runProbeIO(
		t.Context(),
		conn,
		nil,
	); !errors.Is(err, errInvalidProbeSocket) {
		t.Errorf("missing operation: %v", err)
	}

	if err := runProbeIO(
		t.Context(),
		nil,
		func(net.Conn) error {
			return nil
		},
	); !errors.Is(err, errInvalidProbeSocket) {
		t.Errorf("missing socket: %v", err)
	}
}
