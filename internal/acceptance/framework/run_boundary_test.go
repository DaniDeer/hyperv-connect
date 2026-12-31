package framework

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunBoundary(t *testing.T) {
	t.Parallel()

	t.Run("invalid configuration does not acquire time", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(context.Context) error {
					t.Error("invalid configuration invoked operation")
					return nil
				},
			),
		)

		plan.Finalize = func(context.Context) error {
			t.Error("invalid configuration invoked finalizer")
			return nil
		}

		result := runWithClock(
			t.Context(),
			plan,
			Config{},
			clock,
		)

		if result.State != StateFailed ||
			!errors.Is(result.ExecutionError, ErrInvalidConfig) {
			t.Fatalf("invalid configuration accepted: %v", result.Err())
		}

		if clock.reads != 0 ||
			result.Elapsed != 0 ||
			len(result.Steps) != 0 {
			t.Fatal("invalid configuration initiated timed execution")
		}

		if result.PlanID != plan.ID {
			t.Fatal("plan identity not preserved")
		}
	})

	t.Run("plan validation precedes configuration validation", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		result := runWithClock(
			t.Context(),
			Plan{},
			Config{
				FinalizationBudget: -time.Second,
			},
			clock,
		)

		if result.State != StateFailed ||
			!errors.Is(result.ExecutionError, ErrInvalidPlan) {
			t.Fatal("invalid plan identity not preserved")
		}

		if clock.reads != 0 {
			t.Fatal("invalid plan acquired execution time")
		}
	})

	t.Run("invalid dependencies prevent execution", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(context.Context) error {
					t.Error("invalid execution invoked operation")
					return nil
				},
			),
		)

		plan.Finalize = func(context.Context) error {
			t.Error("invalid execution invoked finalizer")
			return nil
		}

		config := Config{
			FinalizationBudget: time.Minute,
		}

		var missingContext context.Context

		result := runWithClock(
			missingContext,
			plan,
			config,
			clock,
		)

		if result.State != StateFailed ||
			!errors.Is(result.ExecutionError, errInvalidExecution) {
			t.Error("missing execution context accepted")
		}

		result = runWithClock(
			t.Context(),
			plan,
			config,
			nil,
		)

		if result.State != StateFailed ||
			!errors.Is(result.ExecutionError, errInvalidExecution) {
			t.Error("missing execution clock accepted")
		}

		if clock.reads != 0 {
			t.Fatal("invalid execution acquired time")
		}
	})

	t.Run("cleanup budget does not constrain technical operations", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		ctx := t.Context()

		expectedDeadline, expectedBounded := ctx.Deadline()

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(actual context.Context) error {
					deadline, bounded := actual.Deadline()

					if deadline != expectedDeadline ||
						bounded != expectedBounded {
						t.Error("finalization budget modified operation context")
					}

					clock.advance(time.Hour)

					return actual.Err()
				},
			),
		)

		result := runWithClock(
			ctx,
			plan,
			Config{
				FinalizationBudget: time.Second,
			},
			clock,
		)

		if result.State != StatePassed || result.Err() != nil {
			t.Fatalf("cleanup budget affected execution: %v", result.Err())
		}

		requireExecutionDuration(t, "run",
			result.Elapsed, time.Hour)

		requireExecutionDuration(t, "operation",
			result.Steps[0].Elapsed, time.Hour)
	})

	t.Run("cancelled lifecycle includes cleanup duration", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		ctx, cancel := context.WithCancelCause(t.Context())
		defer cancel(nil)

		cause := errors.New("execution interrupted")

		finalized := 0

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(context.Context) error {
					clock.advance(2 * time.Second)

					cancel(cause)

					return nil
				},
			),
			sequenceSkip("unreached"),
		)

		plan.Finalize = func(cleanup context.Context) error {
			finalized++

			clock.advance(3 * time.Second)

			return cleanup.Err()
		}

		result := runWithClock(
			ctx,
			plan,
			Config{
				FinalizationBudget: time.Minute,
			},
			clock,
		)

		if result.State != StateCancelled ||
			!errors.Is(result.ExecutionError, context.Canceled) ||
			!errors.Is(result.ExecutionError, cause) {
			t.Fatal("original cancellation identities lost")
		}

		if finalized != 1 || result.FinalizationError != nil {
			t.Fatal("cancelled scenario finalization failed")
		}

		requireSequenceStates(t, result.Steps,
			"operation:cancelled",
			"unreached:not-run",
		)

		requireExecutionDuration(t, "cancelled run",
			result.Elapsed, 5*time.Second)

		requireExecutionDuration(t, "cancelled operation",
			result.Steps[0].Elapsed, 2*time.Second)

		requireExecutionDuration(t, "unreached",
			result.Steps[1].Elapsed, 0)
	})

	t.Run("pre-cancelled lifecycle measures cleanup only", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		plan := sequencePlan(
			sequenceCheck(
				"unreached",
				func(context.Context) error {
					t.Error("cancelled scenario executed technical operation")
					return nil
				},
			),
		)

		plan.Finalize = func(cleanup context.Context) error {
			clock.advance(4 * time.Second)

			return cleanup.Err()
		}

		result := runWithClock(
			ctx,
			plan,
			Config{
				FinalizationBudget: time.Minute,
			},
			clock,
		)

		if result.State != StateCancelled ||
			!errors.Is(result.Err(), context.Canceled) ||
			result.FinalizationError != nil {
			t.Fatal("pre-cancelled lifecycle result changed")
		}

		requireSequenceStates(t, result.Steps,
			"unreached:not-run",
		)

		requireExecutionDuration(t, "run",
			result.Elapsed, 4*time.Second)

		requireExecutionDuration(t, "unreached",
			result.Steps[0].Elapsed, 0)
	})

	t.Run("progress violation still finalizes scenario", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		finalized := 0

		plan := sequencePlan(
			Step{
				ID:    "operation",
				Title: "Invalid progress operation",
				Operation: func(
					_ context.Context,
					progress Progress,
				) error {
					clock.advance(time.Second)

					return progress.Wait(WaitObservation{
						Message: "Unfinished wait",
					})
				},
			},
			sequenceSkip("unreached"),
		)

		plan.Finalize = func(context.Context) error {
			finalized++

			clock.advance(2 * time.Second)

			return nil
		}

		result := runWithClock(
			t.Context(),
			plan,
			Config{
				FinalizationBudget: time.Minute,
			},
			clock,
		)

		if result.State != StateFailed ||
			!errors.Is(result.ExecutionError, ErrInvalidProgress) {
			t.Fatal("progress contract violation not preserved")
		}

		if finalized != 1 || result.FinalizationError != nil {
			t.Fatal("progress failure prevented scenario finalization")
		}

		requireSequenceStates(t, result.Steps,
			"operation:failed",
			"unreached:not-run",
		)

		requireExecutionDuration(t, "run",
			result.Elapsed, 3*time.Second)
	})

	t.Run("backward clock movement during finalization", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(context.Context) error {
					clock.advance(3 * time.Second)
					return nil
				},
			),
		)

		plan.Finalize = func(context.Context) error {
			clock.advance(-5 * time.Second)
			return nil
		}

		result := runWithClock(
			t.Context(),
			plan,
			Config{
				FinalizationBudget: time.Minute,
			},
			clock,
		)

		if result.State != StatePassed || result.Err() != nil {
			t.Fatalf("clock movement changed outcome: %v", result.Err())
		}

		requireExecutionDuration(t, "run",
			result.Elapsed, 0)

		requireExecutionDuration(t, "completed operation",
			result.Steps[0].Elapsed, 3*time.Second)
	})

	t.Run("independent concurrent public runs", func(t *testing.T) {
		const executions = 8

		var operations atomic.Int32
		var finalizations atomic.Int32

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(context.Context) error {
					operations.Add(1)
					return nil
				},
			),
		)

		plan.Finalize = func(context.Context) error {
			finalizations.Add(1)
			return nil
		}

		config := Config{
			FinalizationBudget: time.Minute,
		}

		t.Run("independent executions", func(t *testing.T) {
			for index := range executions {
				t.Run(fmt.Sprintf("execution-%d", index), func(t *testing.T) {
					t.Parallel()

					result := Run(t.Context(), plan, config)

					if result.State != StatePassed || result.Err() != nil {
						t.Fatalf("independent run failed: %v", result.Err())
					}

					requireSequenceStates(t, result.Steps,
						"operation:passed",
					)
				})
			}
		})

		if operations.Load() != executions ||
			finalizations.Load() != executions {
			t.Fatalf(
				"incomplete lifecycle: operations=%d finalizations=%d",
				operations.Load(),
				finalizations.Load(),
			)
		}
	})
}
