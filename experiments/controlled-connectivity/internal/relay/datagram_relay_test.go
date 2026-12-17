package relay

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type datagramTestEndpoint struct {
	ctx       context.Context
	cancel    context.CancelFunc
	incoming  chan []byte
	outgoing  chan []byte
	readErr   error
	writeErr  error
	closeOnce sync.Once
	closed    chan struct{}
}

func newDatagramTestEndpoint() *datagramTestEndpoint {
	ctx, cancel := context.WithCancel(context.Background())

	return &datagramTestEndpoint{
		ctx:      ctx,
		cancel:   cancel,
		incoming: make(chan []byte, 8),
		outgoing: make(chan []byte, 8),
		closed:   make(chan struct{}),
	}
}

func (e *datagramTestEndpoint) Read() ([]byte, error) {
	if e.readErr != nil {
		return nil, e.readErr
	}

	select {
	case <-e.ctx.Done():
		return nil, e.ctx.Err()
	case payload := <-e.incoming:
		return payload, nil
	}
}

func (e *datagramTestEndpoint) Write(payload []byte) error {
	if e.writeErr != nil {
		return e.writeErr
	}

	select {
	case <-e.ctx.Done():
		return e.ctx.Err()
	case e.outgoing <- bytes.Clone(payload):
		return nil
	}
}

func (e *datagramTestEndpoint) Close() error {
	e.closeOnce.Do(func() {
		e.cancel()
		close(e.closed)
	})

	return nil
}

func (e *datagramTestEndpoint) Context() context.Context {
	return e.ctx
}

func (e *datagramTestEndpoint) LocalAddr() netip.AddrPort {
	return netip.AddrPort{}
}

func (e *datagramTestEndpoint) RemoteAddr() netip.AddrPort {
	return netip.AddrPort{}
}

type datagramRelayCompletion struct {
	result DatagramResult
	err    error
}

func startDatagramTestRelay(
	t *testing.T,
	parent context.Context,
	left, right *datagramTestEndpoint,
	idle time.Duration,
) <-chan datagramRelayCompletion {
	t.Helper()

	ctx, cancel := context.WithCancel(parent)

	t.Cleanup(func() {
		cancel()
		_ = left.Close()
		_ = right.Close()
	})

	done := make(chan datagramRelayCompletion, 1)

	go func() {
		result, err := RelayDatagrams(ctx, left, right, idle)

		done <- datagramRelayCompletion{
			result: result,
			err:    err,
		}
	}()

	return done
}

func awaitDatagramRelay(
	t *testing.T,
	done <-chan datagramRelayCompletion,
) datagramRelayCompletion {
	t.Helper()

	select {
	case result := <-done:
		return result
	case <-time.After(5 * time.Second):
		t.Fatal("datagram relay did not terminate")
		return datagramRelayCompletion{}
	}
}

func assertDatagramEndpointsClosed(
	t *testing.T,
	endpoints ...*datagramTestEndpoint,
) {
	t.Helper()

	for _, endpoint := range endpoints {
		select {
		case <-endpoint.closed:
		default:
			t.Fatal("relay returned without closing endpoint")
		}
	}
}

func assertForwardedDatagram(
	t *testing.T,
	endpoint *datagramTestEndpoint,
	expected []byte,
) {
	t.Helper()

	select {
	case payload := <-endpoint.outgoing:
		if !bytes.Equal(payload, expected) {
			t.Fatalf("unexpected datagram: %q", payload)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("datagram was not forwarded")
	}
}

func TestDatagramRelayBidirectional(t *testing.T) {
	left := newDatagramTestEndpoint()
	right := newDatagramTestEndpoint()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := startDatagramTestRelay(
		t, ctx, left, right, 5*time.Second,
	)

	left.incoming <- []byte("request")
	right.incoming <- []byte("response")
	left.incoming <- []byte{}

	assertForwardedDatagram(t, right, []byte("request"))
	assertForwardedDatagram(t, left, []byte("response"))
	assertForwardedDatagram(t, right, []byte{})

	cancel()

	completed := awaitDatagramRelay(t, done)

	if !errors.Is(completed.err, context.Canceled) {
		t.Fatalf("unexpected termination: %v", completed.err)
	}

	if completed.result.LeftToRight != (DatagramTransfer{
		Datagrams: 2,
		Bytes:     7,
	}) {
		t.Fatalf("unexpected outbound statistics: %+v", completed.result)
	}

	if completed.result.RightToLeft != (DatagramTransfer{
		Datagrams: 1,
		Bytes:     8,
	}) {
		t.Fatalf("unexpected inbound statistics: %+v", completed.result)
	}

	assertDatagramEndpointsClosed(t, left, right)
}

func TestDatagramRelayIdleExpiration(t *testing.T) {
	left := newDatagramTestEndpoint()
	right := newDatagramTestEndpoint()

	done := startDatagramTestRelay(
		t, context.Background(), left, right,
		50*time.Millisecond,
	)

	completed := awaitDatagramRelay(t, done)

	if !errors.Is(completed.err, ErrIdleTimeout) {
		t.Fatalf("expected idle expiration: %v", completed.err)
	}

	assertDatagramEndpointsClosed(t, left, right)
}

func TestDatagramRelayParentCancellation(t *testing.T) {
	left := newDatagramTestEndpoint()
	right := newDatagramTestEndpoint()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := startDatagramTestRelay(
		t, ctx, left, right, time.Minute,
	)

	cancel()

	completed := awaitDatagramRelay(t, done)

	if !errors.Is(completed.err, context.Canceled) {
		t.Fatalf("unexpected cancellation result: %v", completed.err)
	}

	assertDatagramEndpointsClosed(t, left, right)
}

func TestDatagramRelayEndpointCancellation(t *testing.T) {
	left := newDatagramTestEndpoint()
	right := newDatagramTestEndpoint()

	done := startDatagramTestRelay(
		t, context.Background(), left, right, time.Minute,
	)

	left.cancel()

	completed := awaitDatagramRelay(t, done)

	if !errors.Is(completed.err, context.Canceled) {
		t.Fatalf("unexpected cancellation result: %v", completed.err)
	}

	assertDatagramEndpointsClosed(t, left, right)
}

func TestDatagramRelayReadFailure(t *testing.T) {
	left := newDatagramTestEndpoint()
	right := newDatagramTestEndpoint()

	expected := errors.New("injected read failure")

	left.readErr = expected

	done := startDatagramTestRelay(
		t, context.Background(), left, right, time.Minute,
	)

	completed := awaitDatagramRelay(t, done)

	if !errors.Is(completed.err, expected) {
		t.Fatalf("read error not propagated: %v", completed.err)
	}

	assertDatagramEndpointsClosed(t, left, right)
}

func TestDatagramRelayWriteFailure(t *testing.T) {
	left := newDatagramTestEndpoint()
	right := newDatagramTestEndpoint()

	expected := errors.New("injected write failure")

	right.writeErr = expected
	left.incoming <- []byte("request")

	done := startDatagramTestRelay(
		t, context.Background(), left, right, time.Minute,
	)

	completed := awaitDatagramRelay(t, done)

	if !errors.Is(completed.err, expected) {
		t.Fatalf("write error not propagated: %v", completed.err)
	}

	if completed.result.LeftToRight.Datagrams != 0 {
		t.Fatal("failed transfer counted as successful")
	}

	assertDatagramEndpointsClosed(t, left, right)
}

type datagramTestTimeout struct{}

func (datagramTestTimeout) Error() string   { return "injected timeout" }
func (datagramTestTimeout) Timeout() bool   { return true }
func (datagramTestTimeout) Temporary() bool { return true }

type timeoutDatagramEndpoint struct {
	*datagramTestEndpoint
	calls      atomic.Int64
	continuous bool
}

func (e *timeoutDatagramEndpoint) Read() ([]byte, error) {
	attempt := e.calls.Add(1)

	if e.continuous || attempt == 1 {
		return nil, datagramTestTimeout{}
	}

	return e.datagramTestEndpoint.Read()
}

func TestDatagramRelayTimeoutRecovery(t *testing.T) {
	left := &timeoutDatagramEndpoint{
		datagramTestEndpoint: newDatagramTestEndpoint(),
	}
	right := newDatagramTestEndpoint()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	t.Cleanup(func() {
		_ = left.Close()
		_ = right.Close()
	})

	done := make(chan datagramRelayCompletion, 1)

	go func() {
		result, err := RelayDatagrams(
			ctx, left, right, 5*time.Second,
		)

		done <- datagramRelayCompletion{result, err}
	}()

	left.incoming <- []byte("after timeout")

	assertForwardedDatagram(t, right, []byte("after timeout"))

	cancel()

	completed := awaitDatagramRelay(t, done)

	if !errors.Is(completed.err, context.Canceled) {
		t.Fatalf("unexpected termination: %v", completed.err)
	}

	if left.calls.Load() < 2 {
		t.Fatal("read was not retried")
	}

	if completed.result.LeftToRight.Datagrams != 1 {
		t.Fatal("unexpected transfer statistics")
	}
}

func TestDatagramRelayRepeatedTimeouts(t *testing.T) {
	left := &timeoutDatagramEndpoint{
		datagramTestEndpoint: newDatagramTestEndpoint(),
		continuous:           true,
	}
	right := newDatagramTestEndpoint()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	t.Cleanup(func() {
		_ = left.Close()
		_ = right.Close()
	})

	done := make(chan datagramRelayCompletion, 1)

	go func() {
		result, err := RelayDatagrams(
			ctx, left, right, time.Minute,
		)

		done <- datagramRelayCompletion{result, err}
	}()

	deadline := time.After(5 * time.Second)
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()

	for left.calls.Load() == 0 {
		select {
		case <-deadline:
			t.Fatal("relay did not begin reading")
		case <-ticker.C:
		}
	}

	started := time.Now()
	initial := left.calls.Load()

	time.Sleep(100 * time.Millisecond)

	cancel()

	completed := awaitDatagramRelay(t, done)

	elapsed := time.Since(started)
	attempts := left.calls.Load() - initial
	maxAttempts := int64(elapsed/datagramTimeoutBackoff) + 2

	if attempts > maxAttempts {
		t.Fatalf("timeout busy loop: %d attempts, maximum %d",
			attempts, maxAttempts)
	}

	if !errors.Is(completed.err, context.Canceled) {
		t.Fatalf("unexpected termination: %v", completed.err)
	}

	assertDatagramEndpointsClosed(
		t, left.datagramTestEndpoint, right,
	)
}

func TestDatagramRelayActivityExtendsIdleTimeout(t *testing.T) {
	left := newDatagramTestEndpoint()
	right := newDatagramTestEndpoint()

	idle := 500 * time.Millisecond

	done := startDatagramTestRelay(
		t, context.Background(), left, right, idle,
	)

	started := time.Now()

	for i := 0; i < 6; i++ {
		time.Sleep(150 * time.Millisecond)

		if i%2 == 0 {
			left.incoming <- []byte{}
			assertForwardedDatagram(t, right, []byte{})
		} else {
			right.incoming <- []byte("activity")
			assertForwardedDatagram(t, left, []byte("activity"))
		}
	}

	if time.Since(started) <= idle {
		t.Fatal("activity test did not exceed initial idle timeout")
	}

	select {
	case completed := <-done:
		t.Fatalf("active relay terminated prematurely: %v",
			completed.err)
	default:
	}

	completed := awaitDatagramRelay(t, done)

	if !errors.Is(completed.err, ErrIdleTimeout) {
		t.Fatalf("expected eventual idle expiration: %v",
			completed.err)
	}

	if completed.result.LeftToRight != (DatagramTransfer{
		Datagrams: 3,
		Bytes:     0,
	}) {
		t.Fatal("empty datagram statistics mismatch")
	}

	if completed.result.RightToLeft != (DatagramTransfer{
		Datagrams: 3,
		Bytes:     24,
	}) {
		t.Fatal("response statistics mismatch")
	}

	assertDatagramEndpointsClosed(t, left, right)
}
