package networkprobe

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"testing"
	"time"
)

var errTCPCapacityTestFailure = errors.New("TCP observation operation failed")

type tcpCapacityObservationTestConn struct {
	net.Conn

	readBytes       int
	readErr         error
	readDeadlineErr error
	resetErr        error
	reads           int
	closed          int
	resets          int
}

func (c *tcpCapacityObservationTestConn) Read(p []byte) (int, error) {
	c.reads++

	if c.readBytes > 0 {
		p[0] = 0x42
	}

	return c.readBytes, c.readErr
}

func (c *tcpCapacityObservationTestConn) SetDeadline(deadline time.Time) error {
	if deadline.IsZero() {
		c.resets++
		return c.resetErr
	}

	return nil
}

func (c *tcpCapacityObservationTestConn) SetReadDeadline(time.Time) error {
	return c.readDeadlineErr
}

func (c *tcpCapacityObservationTestConn) Close() error {
	c.closed++
	return nil
}

func TestTCPObservationProbeTimingContract(t *testing.T) {
	if tcpCapacityObservationWindow != time.Second {
		t.Fatalf("capacity window = %v", tcpCapacityObservationWindow)
	}
}

func TestTCPObservationProbeQuietWindow(t *testing.T) {
	client, server := net.Pipe()

	closeProbeTestResource(t, client)
	closeProbeTestResource(t, server)

	const window = 20 * time.Millisecond

	start := time.Now()

	err := observeTCPQuietFor(t.Context(), client, window)

	if err != nil {
		t.Fatal(err)
	}

	if time.Since(start) < window {
		t.Fatal("observation completed before full quiet window")
	}
}

func TestTCPObservationProbeUnexpectedData(t *testing.T) {
	conn := &tcpCapacityObservationTestConn{
		readBytes: 1,
	}

	err := observeTCPQuietFor(
		t.Context(), conn, 20*time.Millisecond,
	)

	if !errors.Is(err, errTCPCapacityObservationFailed) ||
		conn.reads != 1 ||
		conn.closed != 0 {
		t.Fatalf("unexpected response data error = %v", err)
	}
}

func TestTCPObservationProbeConnectionClosed(t *testing.T) {
	conn := &tcpCapacityObservationTestConn{
		readErr: io.EOF,
	}

	err := observeTCPQuietFor(
		t.Context(), conn, 20*time.Millisecond,
	)

	if !errors.Is(err, errTCPCapacityObservationFailed) ||
		!errors.Is(err, io.EOF) ||
		conn.closed != 0 {
		t.Fatalf("premature connection closure = %v", err)
	}
}

func TestTCPObservationProbeEarlyTimeout(t *testing.T) {
	conn := &tcpCapacityObservationTestConn{
		readErr: os.ErrDeadlineExceeded,
	}

	err := observeTCPQuietFor(
		t.Context(), conn, 20*time.Millisecond,
	)

	if !errors.Is(err, errTCPCapacityObservationFailed) ||
		conn.reads != 1 ||
		conn.closed != 0 {
		t.Fatalf("early timeout accepted: %v", err)
	}
}

func TestTCPObservationProbeNetworkFailure(t *testing.T) {
	conn := &tcpCapacityObservationTestConn{
		readErr: errTCPCapacityTestFailure,
	}

	err := observeTCPQuietFor(
		t.Context(), conn, 20*time.Millisecond,
	)

	if !errors.Is(err, errTCPCapacityObservationFailed) ||
		!errors.Is(err, errTCPCapacityTestFailure) ||
		conn.closed != 0 {
		t.Fatalf("observation network failure = %v", err)
	}
}

func TestTCPObservationProbeDataWithTimeout(t *testing.T) {
	conn := &tcpCapacityObservationTestConn{
		readBytes: 1,
		readErr:   os.ErrDeadlineExceeded,
	}

	err := observeTCPQuietFor(
		t.Context(), conn, 20*time.Millisecond,
	)

	if !errors.Is(err, errTCPCapacityObservationFailed) ||
		conn.reads != 1 ||
		conn.closed != 0 {
		t.Fatalf("response data with timeout accepted: %v", err)
	}
}

func TestTCPObservationProbeNoProgress(t *testing.T) {
	conn := &tcpCapacityObservationTestConn{}

	err := observeTCPQuietFor(
		t.Context(), conn, 20*time.Millisecond,
	)

	if !errors.Is(err, errTCPCapacityObservationFailed) ||
		conn.reads != 1 {
		t.Fatalf("zero-progress read error = %v", err)
	}
}

func TestTCPObservationProbeReadDeadlineFailure(t *testing.T) {
	conn := &tcpCapacityObservationTestConn{
		readDeadlineErr: errTCPCapacityTestFailure,
	}

	err := observeTCPQuietFor(
		t.Context(), conn, 20*time.Millisecond,
	)

	if !errors.Is(err, errTCPCapacityTestFailure) ||
		conn.reads != 0 ||
		conn.closed != 0 {
		t.Fatalf("observation deadline setup error = %v", err)
	}
}

func TestTCPObservationProbeDeadlineResetFailure(t *testing.T) {
	conn := &tcpCapacityObservationTestConn{
		readErr:  io.EOF,
		resetErr: errTCPCapacityTestFailure,
	}

	err := observeTCPQuietFor(
		t.Context(), conn, 20*time.Millisecond,
	)

	if !errors.Is(err, errTCPCapacityTestFailure) ||
		conn.resets != 1 ||
		conn.closed != 0 {
		t.Fatalf("observation deadline reset error = %v", err)
	}
}

func TestTCPObservationProbeCancelledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	conn := &tcpCapacityObservationTestConn{}

	err := observeTCPQuietFor(ctx, conn, 20*time.Millisecond)

	if !errors.Is(err, context.Canceled) ||
		conn.reads != 0 ||
		conn.closed != 0 {
		t.Fatalf("cancelled observation = %v", err)
	}
}

func TestTCPObservationProbeCancellationDuringWindow(t *testing.T) {
	client, server := net.Pipe()

	closeProbeTestResource(t, client)
	closeProbeTestResource(t, server)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	timer := time.AfterFunc(10*time.Millisecond, cancel)
	defer timer.Stop()

	err := observeTCPQuietFor(ctx, client, 100*time.Millisecond)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled quiet window error = %v", err)
	}
}

func TestTCPObservationProbeParentDeadline(t *testing.T) {
	client, server := net.Pipe()

	closeProbeTestResource(t, client)
	closeProbeTestResource(t, server)

	ctx, cancel := context.WithTimeout(
		t.Context(), 10*time.Millisecond,
	)
	defer cancel()

	err := observeTCPQuietFor(ctx, client, 100*time.Millisecond)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("parent deadline error = %v", err)
	}
}

func TestTCPObservationProbeInvalidDependencies(t *testing.T) {
	conn := &tcpCapacityObservationTestConn{}

	for _, window := range []time.Duration{
		0,
		-time.Millisecond,
		2 * time.Second,
	} {
		err := observeTCPQuietFor(t.Context(), conn, window)

		if !errors.Is(err, errInvalidProbeSocket) || conn.reads != 0 {
			t.Fatalf("invalid observation window %v: %v", window, err)
		}
	}

	err := observeTCPQuietFor(t.Context(), nil, time.Second)

	if !errors.Is(err, errInvalidProbeSocket) {
		t.Fatalf("missing socket error = %v", err)
	}
}
