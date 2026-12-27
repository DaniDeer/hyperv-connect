package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"
)

type probeDeadlineTestConn struct {
	net.Conn
	deadlines   []time.Time
	initialFail bool
	resetFail   bool
}

func (conn *probeDeadlineTestConn) SetDeadline(value time.Time) error {
	conn.deadlines = append(conn.deadlines, value)

	if (conn.initialFail && !value.IsZero()) ||
		(conn.resetFail && value.IsZero()) {
		return errProbeSocketTestFailure
	}

	return nil
}

func TestProbeSocketDialExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	conn, err := dialProbe(
		ctx,
		"udp4",
		netip.MustParseAddr("127.0.0.1"),
		netip.MustParseAddrPort("127.0.0.1:53"),
	)

	if conn != nil {
		closeProbeTestResource(t, conn)
		t.Fatal("expired acquisition returned a connection")
	}

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired acquisition: %v", err)
	}
}

func TestProbeSocketIOExpiredDeadline(t *testing.T) {
	conn, _ := probeSocketTestPipe(t)

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	called := false

	err := runProbeIO(ctx, conn, func(net.Conn) error {
		called = true
		return nil
	})

	if called || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired operation: called=%t err=%v", called, err)
	}
}

func TestProbeSocketIODefaultDeadline(t *testing.T) {
	conn := &probeDeadlineTestConn{}

	started := time.Now()

	err := runProbeIO(context.Background(), conn, func(net.Conn) error {
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	finished := time.Now()

	if len(conn.deadlines) != 2 {
		t.Fatalf("deadline operations = %d", len(conn.deadlines))
	}

	deadline := conn.deadlines[0]

	if deadline.Before(started.Add(probeSocketTimeout)) ||
		deadline.After(finished.Add(probeSocketTimeout)) {
		t.Fatal("incorrect default operation deadline")
	}

	if !conn.deadlines[1].IsZero() {
		t.Fatal("temporary deadline was not cleared")
	}
}

func TestProbeSocketIOInitialDeadlineFailure(t *testing.T) {
	conn := &probeDeadlineTestConn{initialFail: true}
	called := false

	err := runProbeIO(t.Context(), conn, func(net.Conn) error {
		called = true
		return nil
	})

	if called || !errors.Is(err, errProbeSocketTestFailure) {
		t.Fatalf("initial deadline: called=%t err=%v", called, err)
	}
}

func TestProbeSocketIOResetFailure(t *testing.T) {
	conn := &probeDeadlineTestConn{resetFail: true}

	err := runProbeIO(t.Context(), conn, func(net.Conn) error {
		return context.Canceled
	})

	if !errors.Is(err, errProbeSocketTestFailure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("operation and reset errors not preserved: %v", err)
	}
}

func TestProbeSocketIOCancellationUnblocksWrite(t *testing.T) {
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

		_, err := actual.Write([]byte{0x42})

		return err
	})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("blocked write cancellation: %v", err)
	}
}
