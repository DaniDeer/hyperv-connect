package relay

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"
	"github.com/DaniDeer/hyperv-connect/internal/session"
)

func TestConcurrentRuntimeRelayCancellation(t *testing.T) {
	const sessionCount = 8

	runtime := lifecycle.New(context.Background())
	defer runtime.Stop()

	manager, err := session.New(
		sessionCount,
		10*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	type activeSession struct {
		left  *instrumentedConn
		right *instrumentedConn
	}

	type sessionOutcome struct {
		index int
		err   error
	}

	active := make([]activeSession, 0, sessionCount)
	results := make(chan sessionOutcome, sessionCount)

	for i := 0; i < sessionCount; i++ {
		parent, releaseHandler, err := runtime.Acquire()
		if err != nil {
			t.Fatal(err)
		}
		defer releaseHandler()

		ctx, releaseSession, err := manager.Acquire(parent)
		if err != nil {
			t.Fatal(err)
		}
		defer releaseSession()

		client, left := newTerminationPair(t)
		server, right := newTerminationPair(t)

		active = append(active, activeSession{
			left:  left,
			right: right,
		})

		go func() {
			_, err := func() (Result, error) {
				defer releaseHandler()
				defer releaseSession()

				return Relay(ctx, left, right)
			}()

			results <- sessionOutcome{
				index: i,
				err:   err,
			}
		}()

		deadline := time.Now().Add(2 * time.Second)

		if err := client.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}

		if err := server.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}

		payload := []byte{testutil.CheckedByte(t, i)}
		writeDone := make(chan error, 1)

		go func() {
			_, err := client.Write(payload)
			writeDone <- err
		}()

		received := make([]byte, len(payload))

		if _, err := io.ReadFull(server, received); err != nil {
			t.Fatal(err)
		}

		if err := <-writeDone; err != nil {
			t.Fatal(err)
		}

		if received[0] != payload[0] {
			t.Fatalf("session %d: payload mismatch", i)
		}
	}

	if runtime.Active() != sessionCount {
		t.Fatalf(
			"expected %d runtime handlers, got %d",
			sessionCount,
			runtime.Active(),
		)
	}

	if manager.Active() != sessionCount {
		t.Fatalf(
			"expected %d active sessions, got %d",
			sessionCount,
			manager.Active(),
		)
	}

	_, releaseExtra, err := manager.Acquire(runtime.Context())
	if err == nil {
		releaseExtra()
		t.Fatal("session capacity exceeded")
	}

	if !errors.Is(err, session.ErrCapacity) {
		t.Fatalf("unexpected capacity error: %v", err)
	}

	t.Logf("%d concurrent relay sessions established", sessionCount)
	t.Log("Additional session rejected at capacity")

	runtime.Stop()

	if _, _, err := runtime.Acquire(); !errors.Is(
		err,
		lifecycle.ErrStopping,
	) {
		t.Fatalf("expected runtime admission rejection, got %v", err)
	}

	waitCtx, cancel := context.WithTimeout(
		context.Background(),
		2*time.Second,
	)
	defer cancel()

	if err := runtime.Wait(waitCtx); err != nil {
		t.Fatalf("runtime drain failed: %v", err)
	}

	for i := 0; i < sessionCount; i++ {
		select {
		case result := <-results:
			if !errors.Is(result.err, context.Canceled) {
				t.Fatalf(
					"session %d: expected cancellation, got %v",
					result.index,
					result.err,
				)
			}

		case <-waitCtx.Done():
			t.Fatal("missing relay termination result")
		}
	}

	for _, conn := range active {
		assertConnectionsClosed(t, conn.left, conn.right)
	}

	if runtime.Active() != 0 {
		t.Fatal("runtime handler leakage")
	}

	if manager.Active() != 0 {
		t.Fatal("session capacity leakage")
	}

	next := lifecycle.New(context.Background())
	defer next.Stop()

	nextManager, err := session.New(
		sessionCount,
		10*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	parent, releaseHandler, err := next.Acquire()
	if err != nil {
		t.Fatal(err)
	}
	defer releaseHandler()

	ctx, releaseSession, err := nextManager.Acquire(parent)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseSession()

	if err := ctx.Err(); err != nil {
		t.Fatalf("new runtime inherited cancellation: %v", err)
	}

	t.Log("All relay sessions canceled")
	t.Log("All relay connections closed exactly once")
	t.Log("Runtime and session counters returned to zero")
	t.Log("Independent runtime admission verified")
}
