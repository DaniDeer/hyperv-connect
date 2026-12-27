package networkprobe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"testing"
	"time"
)

const heldTCPTestWindow = 20 * time.Millisecond

var errHeldTCPTestFailure = errors.New(
	"held TCP test operation failed",
)

type heldTCPTestConn struct {
	net.Conn

	readCount int
	readErr   error
	reads     int
	readSize  int

	deadlineCalls int
	readDeadlines int

	setupErr        error
	readDeadlineErr error
	resetErr        error

	cancel context.CancelFunc
}

func (c *heldTCPTestConn) Read(p []byte) (int, error) {
	c.reads++
	c.readSize = len(p)

	if c.cancel != nil {
		c.cancel()
	}

	if c.readCount > 0 && len(p) > 0 {
		p[0] = 0x42
	}

	return c.readCount, c.readErr
}

func (c *heldTCPTestConn) SetDeadline(
	deadline time.Time,
) error {
	c.deadlineCalls++

	if deadline.IsZero() {
		return c.resetErr
	}

	return c.setupErr
}

func (c *heldTCPTestConn) SetReadDeadline(
	_ time.Time,
) error {
	c.readDeadlines++

	return c.readDeadlineErr
}

func TestHeldTCPProbeTimingContract(t *testing.T) {
	if heldTCPPollWindow != time.Second ||
		heldTCPReadLimit != 65536 {
		t.Fatal("unexpected held TCP observation contract")
	}
}

func TestHeldTCPProbeQuietWindow(t *testing.T) {
	client, server := net.Pipe()

	closeProbeTestResource(t, client)
	closeProbeTestResource(t, server)

	started := time.Now()

	closed, err := pollHeldTCP(
		t.Context(),
		client,
		heldTCPTestWindow,
	)

	if err != nil || closed {
		t.Fatalf("quiet observation: closed=%v err=%v",
			closed, err)
	}

	if time.Since(started) < heldTCPTestWindow {
		t.Fatal("observation completed before quiet window")
	}
}

func TestHeldTCPProbeReceivedData(t *testing.T) {
	conn := &heldTCPTestConn{
		readCount: 1,
	}

	closed, err := pollHeldTCP(
		t.Context(),
		conn,
		heldTCPTestWindow,
	)

	if err != nil || closed ||
		conn.reads != 1 ||
		conn.readSize != heldTCPReadLimit {
		t.Fatalf("data observation: closed=%v reads=%d size=%d err=%v",
			closed, conn.reads, conn.readSize, err)
	}
}

func TestHeldTCPProbeEOF(t *testing.T) {
	conn := &heldTCPTestConn{
		readErr: io.EOF,
	}

	closed, err := pollHeldTCP(
		t.Context(),
		conn,
		heldTCPTestWindow,
	)

	if err != nil || !closed || conn.reads != 1 {
		t.Fatalf("EOF observation: closed=%v err=%v",
			closed, err)
	}
}

func TestHeldTCPProbeDataWithEOF(t *testing.T) {
	conn := &heldTCPTestConn{
		readCount: 1,
		readErr:   io.EOF,
	}

	closed, err := pollHeldTCP(
		t.Context(),
		conn,
		heldTCPTestWindow,
	)

	if err != nil || !closed {
		t.Fatalf("final data and EOF: closed=%v err=%v",
			closed, err)
	}
}

func TestHeldTCPProbeExplicitReset(t *testing.T) {
	for _, failure := range []error{
		syscall.ECONNRESET,
		fmt.Errorf("read failed: %w", syscall.ECONNRESET),
		&net.OpError{
			Op:  "read",
			Net: "tcp",
			Err: syscall.ECONNRESET,
		},
	} {
		conn := &heldTCPTestConn{
			readErr: failure,
		}

		closed, err := pollHeldTCP(
			t.Context(),
			conn,
			heldTCPTestWindow,
		)

		if err != nil || !closed {
			t.Fatalf("explicit reset %v: closed=%v err=%v",
				failure, closed, err)
		}
	}
}

func TestHeldTCPProbeUnrelatedFailure(t *testing.T) {
	for _, failure := range []error{
		errHeldTCPTestFailure,
		syscall.ECONNREFUSED,
		syscall.EHOSTUNREACH,
		net.ErrClosed,
	} {
		conn := &heldTCPTestConn{
			readErr: failure,
		}

		closed, err := pollHeldTCP(
			t.Context(),
			conn,
			heldTCPTestWindow,
		)

		if closed || !errors.Is(err, failure) {
			t.Fatalf("unrelated failure %v: closed=%v err=%v",
				failure, closed, err)
		}
	}
}

func TestHeldTCPProbeMixedTerminationError(t *testing.T) {
	for _, terminal := range []error{
		io.EOF,
		syscall.ECONNRESET,
	} {
		failure := errors.Join(
			terminal,
			errHeldTCPTestFailure,
		)

		conn := &heldTCPTestConn{
			readErr: failure,
		}

		closed, err := pollHeldTCP(
			t.Context(),
			conn,
			heldTCPTestWindow,
		)

		if closed ||
			!errors.Is(err, terminal) ||
			!errors.Is(err, errHeldTCPTestFailure) {
			t.Fatalf("mixed error: closed=%v err=%v",
				closed, err)
		}
	}
}

func TestHeldTCPProbeEarlyTimeout(t *testing.T) {
	conn := &heldTCPTestConn{
		readErr: os.ErrDeadlineExceeded,
	}

	closed, err := pollHeldTCP(
		t.Context(),
		conn,
		heldTCPPollWindow,
	)

	if closed ||
		!errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("early timeout: closed=%v err=%v",
			closed, err)
	}
}

func TestHeldTCPProbeDataWithTimeout(t *testing.T) {
	conn := &heldTCPTestConn{
		readCount: 1,
		readErr:   os.ErrDeadlineExceeded,
	}

	closed, err := pollHeldTCP(
		t.Context(),
		conn,
		heldTCPTestWindow,
	)

	if closed ||
		!errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("data with timeout: closed=%v err=%v",
			closed, err)
	}
}

func TestHeldTCPProbeNoProgress(t *testing.T) {
	conn := &heldTCPTestConn{}

	closed, err := pollHeldTCP(
		t.Context(),
		conn,
		heldTCPTestWindow,
	)

	if closed || !errors.Is(
		err, errHeldTCPObservationFailed,
	) {
		t.Fatalf("no progress: closed=%v err=%v",
			closed, err)
	}
}

func TestHeldTCPProbeDeadlineSetupFailure(t *testing.T) {
	conn := &heldTCPTestConn{
		setupErr: syscall.ECONNRESET,
	}

	closed, err := pollHeldTCP(
		t.Context(),
		conn,
		heldTCPTestWindow,
	)

	if closed ||
		!errors.Is(err, syscall.ECONNRESET) ||
		conn.reads != 0 {
		t.Fatalf("deadline setup: closed=%v reads=%d err=%v",
			closed, conn.reads, err)
	}
}

func TestHeldTCPProbeReadDeadlineFailure(t *testing.T) {
	conn := &heldTCPTestConn{
		readDeadlineErr: io.EOF,
	}

	closed, err := pollHeldTCP(
		t.Context(),
		conn,
		heldTCPTestWindow,
	)

	if closed ||
		!errors.Is(err, io.EOF) ||
		conn.reads != 0 {
		t.Fatalf("read deadline setup: closed=%v reads=%d err=%v",
			closed, conn.reads, err)
	}
}

func TestHeldTCPProbeDeadlineResetFailure(t *testing.T) {
	conn := &heldTCPTestConn{
		readErr:  io.EOF,
		resetErr: errHeldTCPTestFailure,
	}

	closed, err := pollHeldTCP(
		t.Context(),
		conn,
		heldTCPTestWindow,
	)

	if closed ||
		!errors.Is(err, errHeldTCPTestFailure) ||
		conn.reads != 1 {
		t.Fatalf("deadline reset: closed=%v err=%v",
			closed, err)
	}
}

func TestHeldTCPProbeCancelledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	conn := &heldTCPTestConn{}

	closed, err := pollHeldTCP(
		ctx,
		conn,
		heldTCPTestWindow,
	)

	if closed ||
		!errors.Is(err, context.Canceled) ||
		conn.reads != 0 ||
		conn.deadlineCalls != 0 {
		t.Fatalf("cancelled observation: closed=%v reads=%d err=%v",
			closed, conn.reads, err)
	}
}

func TestHeldTCPProbeCancellationDuringRead(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	conn := &heldTCPTestConn{
		readErr: io.EOF,
		cancel:  cancel,
	}

	closed, err := pollHeldTCP(
		ctx,
		conn,
		heldTCPTestWindow,
	)

	if closed ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled terminal observation: closed=%v err=%v",
			closed, err)
	}
}

func TestHeldTCPProbeParentDeadline(t *testing.T) {
	client, server := net.Pipe()

	closeProbeTestResource(t, client)
	closeProbeTestResource(t, server)

	ctx, cancel := context.WithTimeout(
		t.Context(),
		heldTCPTestWindow,
	)
	defer cancel()

	closed, err := pollHeldTCP(
		ctx,
		client,
		heldTCPPollWindow,
	)

	if closed ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("parent deadline: closed=%v err=%v",
			closed, err)
	}
}

func TestHeldTCPProbeInvalidDependencies(t *testing.T) {
	conn := &heldTCPTestConn{}

	cases := []struct {
		ctx    context.Context
		conn   net.Conn
		window time.Duration
	}{
		{nil, conn, heldTCPTestWindow},
		{t.Context(), nil, heldTCPTestWindow},
		{t.Context(), conn, 0},
		{t.Context(), conn, -time.Second},
		{t.Context(), conn, heldTCPPollWindow + time.Second},
	}

	for _, tc := range cases {
		closed, err := pollHeldTCP(
			tc.ctx, tc.conn, tc.window,
		)

		if closed || err == nil {
			t.Fatalf("invalid contract: closed=%v err=%v",
				closed, err)
		}
	}

	if conn.reads != 0 ||
		conn.deadlineCalls != 0 ||
		conn.readDeadlines != 0 {
		t.Fatal("invalid contract operated on connection")
	}
}
