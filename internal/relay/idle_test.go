package relay

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"
)

// idleTestConnection adapts an in-memory connection
// to the relay Connection interface.
type idleTestConnection struct {
	net.Conn
}

func (c idleTestConnection) CloseWrite() error {
	return nil
}

func TestRelayIdleTimeout(t *testing.T) {
	left, leftPeer := net.Pipe()
	right, rightPeer := net.Pipe()

	defer testutil.CloseResource(t, leftPeer)
	defer testutil.CloseResource(t, rightPeer)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		3*time.Second,
	)
	defer cancel()

	result, err := RelayWithIdleTimeout(
		ctx,
		idleTestConnection{left},
		idleTestConnection{right},
		100*time.Millisecond,
	)

	if !errors.Is(err, ErrIdleTimeout) {
		t.Fatalf("expected idle timeout, got %v", err)
	}

	if result.LeftToRight != 0 ||
		result.RightToLeft != 0 {
		t.Fatalf("unexpected transferred bytes: %+v", result)
	}
}

func TestRelayActivityPreventsIdleTimeout(t *testing.T) {
	left, leftPeer := net.Pipe()
	right, rightPeer := net.Pipe()

	defer testutil.CloseResource(t, leftPeer)
	defer testutil.CloseResource(t, rightPeer)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	const idleTimeout = 500 * time.Millisecond
	const interval = 50 * time.Millisecond
	const transfers = 20

	type outcome struct {
		result Result
		err    error
	}

	done := make(chan outcome, 1)

	go func() {
		result, err := RelayWithIdleTimeout(
			ctx,
			idleTestConnection{left},
			idleTestConnection{right},
			idleTimeout,
		)

		done <- outcome{result, err}
	}()

	deadline, _ := ctx.Deadline()

	if err := leftPeer.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	if err := rightPeer.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	writeDone := make(chan error, 1)

	go func() {
		for i := 0; i < transfers; i++ {
			if _, err := leftPeer.Write(
				[]byte{byte(i)},
			); err != nil {
				writeDone <- err
				return
			}

			time.Sleep(interval)
		}

		writeDone <- nil
	}()

	for i := 0; i < transfers; i++ {
		var received [1]byte

		if _, err := io.ReadFull(
			rightPeer,
			received[:],
		); err != nil {
			t.Fatalf("transfer %d failed: %v", i, err)
		}

		if received[0] != byte(i) {
			t.Fatalf("unexpected byte at transfer %d", i)
		}
	}

	if err := <-writeDone; err != nil {
		t.Fatal(err)
	}

	// Stop sending data and verify that the relay
	// eventually terminates due to inactivity.
	select {
	case got := <-done:
		if !errors.Is(got.err, ErrIdleTimeout) {
			t.Fatalf("expected idle timeout, got %v", got.err)
		}

		if got.result.LeftToRight != transfers {
			t.Fatalf("unexpected result: %+v", got.result)
		}

		if got.result.RightToLeft != 0 {
			t.Fatalf("unexpected reverse traffic: %+v", got.result)
		}

	case <-ctx.Done():
		t.Fatal("relay did not terminate after inactivity")
	}
}

func TestRelayIdleTimeoutParentCancellation(t *testing.T) {
	left, leftPeer := net.Pipe()
	right, rightPeer := net.Pipe()

	defer testutil.CloseResource(t, leftPeer)
	defer testutil.CloseResource(t, rightPeer)

	ctx, cancel := context.WithCancel(
		context.Background(),
	)
	defer cancel()

	done := make(chan error, 1)

	go func() {
		_, err := RelayWithIdleTimeout(
			ctx,
			idleTestConnection{left},
			idleTestConnection{right},
			10*time.Second,
		)

		done <- err
	}()

	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation, got %v", err)
		}

	case <-time.After(2 * time.Second):
		t.Fatal("relay did not terminate after cancellation")
	}
}
