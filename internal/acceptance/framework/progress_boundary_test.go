package framework

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestProgressBoundary(t *testing.T) {
	t.Parallel()

	t.Run("repeated wait cycles", func(t *testing.T) {
		progress := newOperationProgress(t.Context())

		for range 100 {
			observation := WaitObservation{
				Message:  "Waiting for dependency",
				Deadline: time.Now().Add(time.Minute),
			}

			if err := progress.Wait(observation); err != nil {
				t.Fatal(err)
			}

			waiting := progress.snapshot()

			if waiting.State != StateWaiting ||
				waiting.Observation != observation ||
				waiting.Closed {
				t.Fatal("wait observation not preserved")
			}

			if err := progress.Resume(); err != nil {
				t.Fatal(err)
			}

			running := progress.snapshot()

			if running.State != StateRunning ||
				running.Observation != (WaitObservation{}) ||
				running.Closed {
				t.Fatal("resume did not restore running state")
			}
		}

		if err := progress.finish(nil); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("duplicate wait preserves observation", func(t *testing.T) {
		progress := newOperationProgress(t.Context())

		original := WaitObservation{
			Message: "Original observation",
		}

		if err := progress.Wait(original); err != nil {
			t.Fatal(err)
		}

		err := progress.Wait(WaitObservation{
			Message: "Replacement observation",
		})

		if !errors.Is(err, ErrInvalidProgress) {
			t.Fatalf("duplicate wait accepted: %v", err)
		}

		if progress.snapshot().Observation != original {
			t.Fatal("invalid transition replaced valid observation")
		}

		if err := progress.Resume(); err != nil {
			t.Fatal(err)
		}

		if err := progress.finish(nil); !errors.Is(err, ErrInvalidProgress) {
			t.Fatal("successful resume erased previous contract violation")
		}
	})

	t.Run("invalid observation messages", func(t *testing.T) {
		messages := []string{
			"",
			"   ",
			"line\nbreak",
			"carriage\rreturn",
			"\x1b[31m",
			"hidden\u200bcharacter",
			string([]byte{0xff}),
			strings.Repeat("x", maxTitleLength+1),
		}

		for _, message := range messages {
			progress := newOperationProgress(t.Context())
			before := progress.snapshot()

			err := progress.Wait(WaitObservation{
				Message: message,
			})

			if !errors.Is(err, ErrInvalidProgress) {
				t.Fatalf("invalid message accepted: %q", message)
			}

			if progress.snapshot() != before {
				t.Fatal("invalid observation modified active state")
			}

			if err := progress.finish(nil); !errors.Is(err, ErrInvalidProgress) {
				t.Fatal("ignored observation violation was not retained")
			}
		}
	})

	t.Run("maximum valid observation message", func(t *testing.T) {
		progress := newOperationProgress(t.Context())

		observation := WaitObservation{
			Message: strings.Repeat("x", maxTitleLength),
		}

		if err := progress.Wait(observation); err != nil {
			t.Fatal(err)
		}

		if err := progress.Resume(); err != nil {
			t.Fatal(err)
		}

		if err := progress.finish(nil); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("observation does not establish a context deadline", func(t *testing.T) {
		ctx := t.Context()

		originalDeadline, originallyBounded := ctx.Deadline()

		progress := newOperationProgress(ctx)

		observation := WaitObservation{
			Message:  "Observed dependency deadline",
			Deadline: time.Now().Add(time.Second),
		}

		if err := progress.Wait(observation); err != nil {
			t.Fatal(err)
		}

		deadline, bounded := ctx.Deadline()

		if deadline != originalDeadline || bounded != originallyBounded {
			t.Fatal("progress changed the caller context deadline")
		}

		if progress.snapshot().Observation != observation {
			t.Fatal("descriptive observation deadline not preserved")
		}

		if err := progress.Resume(); err != nil {
			t.Fatal(err)
		}

		if err := progress.finish(nil); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("cancelled waiting operation", func(t *testing.T) {
		ctx, cancel := context.WithCancelCause(t.Context())
		defer cancel(nil)

		cause := errors.New("original cancellation cause")

		plan := sequencePlan(
			Step{
				ID:    "waiting",
				Title: "Waiting operation",
				Operation: func(_ context.Context, progress Progress) error {
					if err := progress.Wait(WaitObservation{
						Message: "Waiting for dependency",
					}); err != nil {
						return err
					}

					cancel(cause)

					return nil
				},
			},
			sequenceSkip("optional"),
		)

		result := runSequential(ctx, plan, executeOperation)

		if result.State != StateCancelled {
			t.Fatalf("unexpected state: %s", result.State)
		}

		if !errors.Is(result.Err(), context.Canceled) ||
			!errors.Is(result.Err(), cause) {
			t.Fatal("original cancellation identity lost")
		}

		if errors.Is(result.Err(), ErrInvalidProgress) {
			t.Fatal("cancellation incorrectly requires resume")
		}

		requireSequenceStates(t, result.Steps,
			"waiting:cancelled",
			"optional:not-run",
		)
	})

	t.Run("cancelled progress cannot transition", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		progress := newOperationProgress(ctx)

		if err := progress.Wait(WaitObservation{
			Message: "Waiting for dependency",
		}); err != nil {
			t.Fatal(err)
		}

		cancel()

		before := progress.snapshot()

		if err := progress.Resume(); !errors.Is(err, context.Canceled) {
			t.Fatalf("resume did not preserve cancellation: %v", err)
		}

		if err := progress.Wait(WaitObservation{
			Message: "Another observation",
		}); !errors.Is(err, context.Canceled) {
			t.Fatalf("wait did not preserve cancellation: %v", err)
		}

		if progress.snapshot() != before {
			t.Fatal("cancelled progress changed state")
		}

		if err := progress.finish(nil); err != nil {
			t.Fatalf("cancellation recorded as progress violation: %v", err)
		}

		if err := progress.Resume(); !errors.Is(err, ErrProgressClosed) {
			t.Fatalf("closed progress not rejected: %v", err)
		}
	})

	t.Run("expired execution deadline", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(
			t.Context(),
			time.Now().Add(-time.Second),
		)
		defer cancel()

		progress := newOperationProgress(ctx)

		err := progress.Wait(WaitObservation{
			Message: "Expired execution",
		})

		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("execution deadline not preserved: %v", err)
		}

		if progress.snapshot().State != StateRunning {
			t.Fatal("expired execution entered waiting state")
		}
	})

	t.Run("technical failure and progress violation coexist", func(t *testing.T) {
		failure := errors.New("original technical failure")

		step := Step{
			ID:    "failing",
			Title: "Failing operation",
			Operation: func(_ context.Context, progress Progress) error {
				if err := progress.Resume(); !errors.Is(err, ErrInvalidProgress) {
					t.Fatalf("invalid resume accepted: %v", err)
				}

				return failure
			},
		}

		result := runSequential(
			t.Context(),
			sequencePlan(step),
			executeOperation,
		)

		if result.State != StateFailed {
			t.Fatalf("unexpected result state: %s", result.State)
		}

		if !errors.Is(result.Err(), failure) ||
			!errors.Is(result.Err(), ErrInvalidProgress) {
			t.Fatal("combined error identities not preserved")
		}
	})

	t.Run("framework independent check remains transparent", func(t *testing.T) {
		calls := 0

		step := sequenceCheck(
			"independent",
			func(context.Context) error {
				calls++
				return nil
			},
		)

		result := runSequential(
			t.Context(),
			sequencePlan(step),
			executeOperation,
		)

		if result.State != StatePassed ||
			result.Err() != nil ||
			calls != 1 {
			t.Fatal("framework-independent check semantics changed")
		}
	})

	t.Run("operation progress isolation", func(t *testing.T) {
		var first Progress

		plan := sequencePlan(
			Step{
				ID:    "first",
				Title: "First operation",
				Operation: func(_ context.Context, progress Progress) error {
					first = progress
					return nil
				},
			},
			Step{
				ID:    "second",
				Title: "Second operation",
				Operation: func(_ context.Context, progress Progress) error {
					if first == nil || first == progress {
						t.Fatal("operations share progress capability")
					}

					if err := first.Wait(WaitObservation{
						Message: "Late observation",
					}); !errors.Is(err, ErrProgressClosed) {
						t.Fatalf("late observation accepted: %v", err)
					}

					if err := first.Resume(); !errors.Is(err, ErrProgressClosed) {
						t.Fatalf("late resume accepted: %v", err)
					}

					if err := progress.Wait(WaitObservation{
						Message: "Current operation",
					}); err != nil {
						return err
					}

					return progress.Resume()
				},
			},
		)

		result := runSequential(t.Context(), plan, executeOperation)

		if result.State != StatePassed || result.Err() != nil {
			t.Fatalf("operation isolation failed: %v", result.Err())
		}
	})

	t.Run("concurrent observations are serialized", func(t *testing.T) {
		progress := newOperationProgress(t.Context())

		const workers = 8

		results := make(chan error, workers)

		var group sync.WaitGroup

		for range workers {
			group.Go(func() {
				results <- progress.Wait(WaitObservation{
					Message: "Concurrent observation",
				})

				_ = progress.snapshot()
			})
		}

		group.Wait()
		close(results)

		accepted := 0
		rejected := 0

		for err := range results {
			switch {
			case err == nil:
				accepted++

			case errors.Is(err, ErrInvalidProgress):
				rejected++

			default:
				t.Fatalf("unexpected observation result: %v", err)
			}
		}

		if accepted != 1 || rejected != workers-1 {
			t.Fatalf("unexpected results: accepted=%d rejected=%d",
				accepted, rejected)
		}

		if progress.snapshot().State != StateWaiting {
			t.Fatal("concurrent transitions corrupted state")
		}

		if err := progress.Resume(); err != nil {
			t.Fatal(err)
		}

		if err := progress.finish(nil); !errors.Is(err, ErrInvalidProgress) {
			t.Fatal("concurrent violations were discarded")
		}
	})

	t.Run("closed progress remains immutable", func(t *testing.T) {
		progress := newOperationProgress(t.Context())

		if err := progress.finish(nil); err != nil {
			t.Fatal(err)
		}

		before := progress.snapshot()

		for range 100 {
			if err := progress.Wait(WaitObservation{
				Message: "Late observation",
			}); !errors.Is(err, ErrProgressClosed) {
				t.Fatalf("late observation accepted: %v", err)
			}

			if err := progress.Resume(); !errors.Is(err, ErrProgressClosed) {
				t.Fatalf("late resume accepted: %v", err)
			}
		}

		if err := progress.finish(nil); !errors.Is(err, ErrProgressClosed) {
			t.Fatalf("duplicate completion accepted: %v", err)
		}

		if progress.snapshot() != before {
			t.Fatal("closed progress state modified")
		}
	})
}
