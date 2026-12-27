package networkprobe

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"syscall"
	"testing"
	"time"
)

type cyclicUDPRefusalTestError struct{}

func (err *cyclicUDPRefusalTestError) Error() string {
	return "cyclic test error"
}

func (err *cyclicUDPRefusalTestError) Unwrap() error {
	return err
}

func TestUDPDeniedProbeExplicitRefusalBoundaries(t *testing.T) {
	for _, err := range []error{
		syscall.ECONNREFUSED,
		fmt.Errorf("wrapped: %w", syscall.ECONNREFUSED),
		fmt.Errorf("outer: %w",
			fmt.Errorf("inner: %w", syscall.ECONNREFUSED)),
	} {
		if !explicitUDPRefusal(err) {
			t.Errorf("explicit refusal rejected: %v", err)
		}
	}

	for _, err := range []error{
		nil,
		syscall.ECONNRESET,
		context.Canceled,
		context.DeadlineExceeded,
		errors.Join(syscall.ECONNREFUSED, context.Canceled),
		errors.Join(syscall.ECONNREFUSED, errProbeSocketTestFailure),
		&cyclicUDPRefusalTestError{},
	} {
		if explicitUDPRefusal(err) {
			t.Errorf("unexpected refusal classification: %v", err)
		}
	}

	var wrapped error = syscall.ECONNREFUSED

	for range udpRefusalMaxErrorDepth {
		wrapped = fmt.Errorf("wrapped: %w", wrapped)
	}

	if explicitUDPRefusal(wrapped) {
		t.Fatal("error inspection exceeded its depth boundary")
	}
}

type udpDeniedCancelTestConn struct {
	*udpProbeTestConn
	cancel context.CancelFunc
}

func (conn *udpDeniedCancelTestConn) Write(data []byte) (int, error) {
	conn.cancel()

	return conn.udpProbeTestConn.Write(data)
}

func TestUDPDeniedProbeCancellationAfterRefusal(t *testing.T) {
	f := newUDPProbeTestFixture(t)
	f.conn.writeErr = syscall.ECONNREFUSED

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	conn := &udpDeniedCancelTestConn{
		udpProbeTestConn: f.conn,
		cancel:           cancel,
	}

	dial := func(
		context.Context,
		string,
		netip.Addr,
		netip.AddrPort,
	) (net.Conn, error) {
		return conn, nil
	}

	err := probeUDPDeniedWith(
		ctx,
		f.source,
		f.target,
		dial,
		bytes.NewReader([]byte{0x12, 0x34}),
	)

	if !errors.Is(err, context.Canceled) ||
		f.conn.writes != 1 ||
		f.conn.closed != 1 {
		t.Fatalf("cancelled refusal accepted: %v", err)
	}
}

type udpDeniedPartialRefusalTestConn struct {
	*udpProbeTestConn
}

func (conn *udpDeniedPartialRefusalTestConn) Write([]byte) (int, error) {
	conn.writes++

	return 1, syscall.ECONNREFUSED
}

func TestUDPDeniedProbePartialWriteWithRefusal(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	conn := &udpDeniedPartialRefusalTestConn{
		udpProbeTestConn: f.conn,
	}

	dial := func(
		context.Context,
		string,
		netip.Addr,
		netip.AddrPort,
	) (net.Conn, error) {
		return conn, nil
	}

	err := probeUDPDeniedWith(
		t.Context(),
		f.source,
		f.target,
		dial,
		bytes.NewReader([]byte{0x12, 0x34}),
	)

	if err == nil ||
		f.conn.writes != 1 ||
		f.conn.reads != 0 ||
		f.conn.closed != 1 {
		t.Fatalf("partial write refusal accepted: %v", err)
	}
}

func TestUDPDeniedProbeNativeUnexpectedResponse(t *testing.T) {
	listener := newUDPProbeListener(t)
	completed := make(chan error, 1)

	go func() {
		var buffer [udpProbeMaxDatagramSize]byte

		_, peer, err := listener.ReadFrom(buffer[:])
		if err == nil {
			_, err = listener.WriteTo([]byte{0x42}, peer)
		}

		completed <- err
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	source := netip.MustParseAddr("127.0.0.1")
	target := netip.MustParseAddrPort(listener.LocalAddr().String())

	err := probeUDPDenied(ctx, source, target)

	if !errors.Is(err, errUDPProbeFailed) {
		t.Fatalf("unexpected native UDP response accepted: %v", err)
	}

	if err := <-completed; err != nil {
		t.Fatal(err)
	}
}
