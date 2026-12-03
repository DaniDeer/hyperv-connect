package relay

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// instrumentedConn exposes read and write entry points
// for deterministic relay termination tests.
type instrumentedConn struct {
	net.Conn

	readStarted  chan struct{}
	writeStarted chan struct{}

	readOnce  sync.Once
	writeOnce sync.Once

	closeCount atomic.Int32

	writeErr error
}

func newInstrumentedConn(conn net.Conn) *instrumentedConn {
	return &instrumentedConn{
		Conn:         conn,
		readStarted:  make(chan struct{}),
		writeStarted: make(chan struct{}),
	}
}

func (c *instrumentedConn) Read(p []byte) (int, error) {
	c.readOnce.Do(func() {
		close(c.readStarted)
	})

	return c.Conn.Read(p)
}

func (c *instrumentedConn) Write(p []byte) (int, error) {
	c.writeOnce.Do(func() {
		close(c.writeStarted)
	})

	if c.writeErr != nil {
		return 0, c.writeErr
	}

	return c.Conn.Write(p)
}

func (c *instrumentedConn) Close() error {
	c.closeCount.Add(1)
	return c.Conn.Close()
}

// net.Pipe does not implement TCP half-close.
//
// These tests exercise abnormal termination paths only.
// Native TCP half-close is covered by the existing tests.
func (c *instrumentedConn) CloseWrite() error {
	return errors.New("half-close unsupported by test connection")
}

type terminationOutcome struct {
	result Result
	err    error
}

func waitForOperation(t *testing.T, started <-chan struct{}) {
	t.Helper()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("expected I/O operation did not start")
	}
}

func waitForTermination(
	t *testing.T,
	done <-chan terminationOutcome,
) terminationOutcome {
	t.Helper()

	select {
	case outcome := <-done:
		return outcome

	case <-time.After(2 * time.Second):
		t.Fatal("relay did not terminate")
		return terminationOutcome{}
	}
}

func assertConnectionsClosed(
	t *testing.T,
	connections ...*instrumentedConn,
) {
	t.Helper()

	for _, conn := range connections {
		if count := conn.closeCount.Load(); count != 1 {
			t.Fatalf(
				"expected exactly one relay close, got %d",
				count,
			)
		}
	}
}

func newTerminationPair(
	t *testing.T,
) (net.Conn, *instrumentedConn) {
	t.Helper()

	peer, conn := net.Pipe()

	t.Cleanup(func() {
		_ = peer.Close()
		_ = conn.Close()
	})

	return peer, newInstrumentedConn(conn)
}

func TestRelayCancellationDuringBlockedWrite(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client, left := newTerminationPair(t)
	_, right := newTerminationPair(t)

	done := make(chan terminationOutcome, 1)

	go func() {
		result, err := Relay(ctx, left, right)
		done <- terminationOutcome{result, err}
	}()

	senderDone := make(chan error, 1)

	go func() {
		_, err := client.Write(make([]byte, BufferSize))
		senderDone <- err
	}()

	waitForOperation(t, right.writeStarted)
	waitForOperation(t, right.readStarted)

	cancel()

	outcome := waitForTermination(t, done)

	if !errors.Is(outcome.err, context.Canceled) {
		t.Fatalf(
			"expected context cancellation, got %v",
			outcome.err,
		)
	}

	select {
	case err := <-senderDone:
		if err != nil {
			t.Fatal(err)
		}

	case <-time.After(2 * time.Second):
		t.Fatal("sender did not terminate")
	}

	assertConnectionsClosed(t, left, right)

	t.Log("Blocked write terminated by cancellation")
	t.Log("Opposite read direction terminated")
	t.Log("Both connections closed exactly once")
}

func TestRelayCancellationDuringBlockedReads(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	_, left := newTerminationPair(t)
	_, right := newTerminationPair(t)

	done := make(chan terminationOutcome, 1)

	go func() {
		result, err := Relay(ctx, left, right)
		done <- terminationOutcome{result, err}
	}()

	waitForOperation(t, left.readStarted)
	waitForOperation(t, right.readStarted)

	cancel()

	outcome := waitForTermination(t, done)

	if !errors.Is(outcome.err, context.Canceled) {
		t.Fatalf(
			"expected context cancellation, got %v",
			outcome.err,
		)
	}

	assertConnectionsClosed(t, left, right)

	t.Log("Both pending read operations terminated")
}

func TestRelayDeadlineExceeded(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		200*time.Millisecond,
	)
	defer cancel()

	_, left := newTerminationPair(t)
	_, right := newTerminationPair(t)

	done := make(chan terminationOutcome, 1)

	go func() {
		result, err := Relay(ctx, left, right)
		done <- terminationOutcome{result, err}
	}()

	outcome := waitForTermination(t, done)

	if !errors.Is(outcome.err, context.DeadlineExceeded) {
		t.Fatalf(
			"expected deadline exceeded, got %v",
			outcome.err,
		)
	}

	assertConnectionsClosed(t, left, right)

	t.Log("Context deadline terminated the relay")
}

func TestRelayTransferFailureTerminatesBothDirections(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	client, left := newTerminationPair(t)
	_, right := newTerminationPair(t)

	injectedErr := errors.New("injected write failure")
	right.writeErr = injectedErr

	done := make(chan terminationOutcome, 1)

	go func() {
		result, err := Relay(ctx, left, right)
		done <- terminationOutcome{result, err}
	}()

	waitForOperation(t, right.readStarted)

	senderDone := make(chan error, 1)

	go func() {
		_, err := client.Write([]byte("transfer-failure-test"))
		senderDone <- err
	}()

	waitForOperation(t, right.writeStarted)

	outcome := waitForTermination(t, done)

	if !errors.Is(outcome.err, injectedErr) {
		t.Fatalf(
			"expected injected transfer failure, got %v",
			outcome.err,
		)
	}

	if ctx.Err() != nil {
		t.Fatal("relay depended on context cancellation")
	}

	select {
	case err := <-senderDone:
		if err != nil {
			t.Fatal(err)
		}

	case <-time.After(2 * time.Second):
		t.Fatal("sender did not terminate")
	}

	assertConnectionsClosed(t, left, right)

	t.Log("Original transfer error preserved")
	t.Log("Opposite transfer direction terminated")
	t.Log("Cleanup completed without context cancellation")
}

func TestRelayAlreadyCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, left := newTerminationPair(t)
	_, right := newTerminationPair(t)

	result, err := Relay(ctx, left, right)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context cancellation, got %v", err)
	}

	if result != (Result{}) {
		t.Fatalf("unexpected transfer counters: %+v", result)
	}

	assertConnectionsClosed(t, left, right)

	for _, conn := range []*instrumentedConn{left, right} {
		select {
		case <-conn.readStarted:
			t.Fatal("read started after context cancellation")
		default:
		}

		select {
		case <-conn.writeStarted:
			t.Fatal("write started after context cancellation")
		default:
		}
	}

	t.Log("Canceled context rejected before data transfer")
	t.Log("Owned connections released")
}

func TestRelayPeerClosure(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	client, left := newTerminationPair(t)
	_, right := newTerminationPair(t)

	done := make(chan terminationOutcome, 1)

	go func() {
		result, err := Relay(ctx, left, right)
		done <- terminationOutcome{result, err}
	}()

	waitForOperation(t, left.readStarted)
	waitForOperation(t, right.readStarted)

	if err := client.Close(); err != nil {
		t.Fatal(err)
	}

	outcome := waitForTermination(t, done)

	if outcome.err == nil {
		t.Fatal("expected half-close failure")
	}

	if errors.Is(outcome.err, io.EOF) {
		t.Fatal("unexpected unhandled EOF")
	}

	if ctx.Err() != nil {
		t.Fatal("relay depended on context cancellation")
	}

	assertConnectionsClosed(t, left, right)

	t.Log("Half-close failure terminated both directions")
}
