package lifecycle

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestShutdownStepOrder(t *testing.T) {
	var order []string

	names := []string{
		"close transport",
		"stop services",
		"drain handlers",
		"drain workers",
		"destroy stack",
	}

	steps := make([]ShutdownStep, 0, len(names))

	for _, name := range names {
		steps = append(steps, ShutdownStep{
			Name: name,
			Run: func(context.Context) error {
				order = append(order, name)
				return nil
			},
		})
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		2*time.Second,
	)
	defer cancel()

	if err := Shutdown(ctx, steps...); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(order, names) {
		t.Fatalf(
			"unexpected shutdown order: %v",
			order,
		)
	}

	t.Log("All shutdown steps completed in order")
}

func TestShutdownStepFailure(t *testing.T) {
	injectedErr := errors.New("injected cleanup failure")

	var subsequentStarted atomic.Bool

	err := Shutdown(
		context.Background(),

		ShutdownStep{
			Name: "close transport",
			Run: func(context.Context) error {
				return nil
			},
		},

		ShutdownStep{
			Name: "drain handlers",
			Run: func(context.Context) error {
				return injectedErr
			},
		},

		ShutdownStep{
			Name: "destroy stack",
			Run: func(context.Context) error {
				subsequentStarted.Store(true)
				return nil
			},
		},
	)

	if !errors.Is(err, injectedErr) {
		t.Fatalf(
			"expected original cleanup error, got %v",
			err,
		)
	}

	if !strings.Contains(err.Error(), "drain handlers") {
		t.Fatalf("missing shutdown step name: %v", err)
	}

	if subsequentStarted.Load() {
		t.Fatal("subsequent shutdown step started")
	}

	t.Log("Original shutdown error preserved")
	t.Log("Failed shutdown step identified")
	t.Log("Subsequent cleanup steps not started")
}

func TestShutdownBlockedStep(t *testing.T) {
	started := make(chan struct{})
	unblock := make(chan struct{})
	finished := make(chan struct{})

	defer close(unblock)

	var subsequentStarted atomic.Bool

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)

	go func() {
		done <- Shutdown(
			ctx,

			ShutdownStep{
				Name: "destroy stack",
				Run: func(context.Context) error {
					close(started)
					defer close(finished)

					// Simulate a cleanup operation that
					// cannot observe context cancellation.
					<-unblock

					return nil
				},
			},

			ShutdownStep{
				Name: "next runtime",
				Run: func(context.Context) error {
					subsequentStarted.Store(true)
					return nil
				},
			},
		)
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("blocked shutdown step did not start")
	}

	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf(
				"expected cancellation, got %v",
				err,
			)
		}

		if !strings.Contains(err.Error(), "destroy stack") {
			t.Fatalf(
				"missing blocked step name: %v",
				err,
			)
		}

	case <-time.After(2 * time.Second):
		t.Fatal("shutdown coordinator remained blocked")
	}

	if subsequentStarted.Load() {
		t.Fatal("subsequent shutdown step started")
	}

	select {
	case <-finished:
		t.Fatal("blocked operation unexpectedly completed")
	default:
	}

	t.Log("Blocked operation detected")
	t.Log("Coordinator returned without waiting indefinitely")
	t.Log("Blocked operation remains active until released")
}

func TestShutdownDeadlineExceeded(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		200*time.Millisecond,
	)
	defer cancel()

	var subsequentStarted atomic.Bool

	done := make(chan error, 1)

	go func() {
		done <- Shutdown(
			ctx,

			ShutdownStep{
				Name: "drain handlers",
				Run: func(ctx context.Context) error {
					<-ctx.Done()
					return ctx.Err()
				},
			},

			ShutdownStep{
				Name: "destroy stack",
				Run: func(context.Context) error {
					subsequentStarted.Store(true)
					return nil
				},
			},
		)
	}()

	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf(
				"expected deadline exceeded, got %v",
				err,
			)
		}

		if !strings.Contains(err.Error(), "drain handlers") {
			t.Fatalf("missing failed step name: %v", err)
		}

	case <-time.After(2 * time.Second):
		t.Fatal("shutdown deadline was not enforced")
	}

	if subsequentStarted.Load() {
		t.Fatal("subsequent shutdown step started")
	}

	t.Log("Shutdown deadline enforced")
}

func TestShutdownAlreadyCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var started atomic.Bool

	err := Shutdown(
		ctx,
		ShutdownStep{
			Name: "close transport",
			Run: func(context.Context) error {
				started.Store(true)
				return nil
			},
		},
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf(
			"expected context cancellation, got %v",
			err,
		)
	}

	if started.Load() {
		t.Fatal("shutdown step started after cancellation")
	}

	t.Log("Canceled shutdown rejected before execution")
}
