package framework

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func TestScenarioFinalizationBoundary(t *testing.T) {
	t.Parallel()

	t.Run("successful cleanup preserves execution failure", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		failure := errors.New("original execution failure")

		calls := 0

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(context.Context) error {
					return failure
				},
			),
		)

		plan.Finalize = func(context.Context) error {
			calls++
			return nil
		}

		result := runWithFinalization(
			t.Context(),
			plan,
			executeOperation,
			clock,
			finalizationTestBudget,
		)

		if result.State != StateFailed ||
			!errors.Is(result.ExecutionError, failure) ||
			!errors.Is(result.Err(), failure) {
			t.Fatal("successful cleanup hid execution failure")
		}

		if calls != 1 || result.FinalizationError != nil {
			t.Fatal("unexpected finalization outcome")
		}
	})

	t.Run("failed cleanup prevents cancelled run from passing", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		ctx, cancel := context.WithCancelCause(t.Context())
		defer cancel(nil)

		cause := errors.New("execution interrupted")
		failure := errors.New("mandatory cleanup failed")

		calls := 0

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(context.Context) error {
					cancel(cause)
					return nil
				},
			),
		)

		plan.Finalize = func(context.Context) error {
			calls++
			return failure
		}

		result := runWithFinalization(
			ctx,
			plan,
			executeOperation,
			clock,
			finalizationTestBudget,
		)

		if result.State != StateFailed {
			t.Fatalf("unexpected overall state: %s", result.State)
		}

		if calls != 1 {
			t.Errorf("finalizer invoked %d times", calls)
		}

		if !errors.Is(result.ExecutionError, context.Canceled) ||
			!errors.Is(result.ExecutionError, cause) {
			t.Error("original cancellation identities lost")
		}

		if !errors.Is(result.FinalizationError, failure) {
			t.Error("finalization failure identity lost")
		}

		if !errors.Is(result.Err(), context.Canceled) ||
			!errors.Is(result.Err(), cause) ||
			!errors.Is(result.Err(), failure) {
			t.Error("combined error identities lost")
		}

		requireSequenceStates(t, result.Steps,
			"operation:cancelled",
		)
	})

	t.Run("expired execution deadline does not expire cleanup", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		ctx, cancel := context.WithDeadline(
			t.Context(),
			time.Unix(1, 0),
		)
		defer cancel()

		calls := 0

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(context.Context) error {
					t.Error("operation executed after expired deadline")
					return nil
				},
			),
		)

		plan.Finalize = func(cleanup context.Context) error {
			calls++

			if cleanup.Err() != nil {
				t.Error("cleanup inherited expired execution deadline")
			}

			deadline, bounded := cleanup.Deadline()

			if !bounded || !deadline.After(time.Now()) {
				t.Error("cleanup lacks an independent active deadline")
			}

			return nil
		}

		result := runWithFinalization(
			ctx,
			plan,
			executeOperation,
			clock,
			finalizationTestBudget,
		)

		if result.State != StateFailed ||
			!errors.Is(result.ExecutionError, context.DeadlineExceeded) {
			t.Fatal("execution deadline failure not preserved")
		}

		if calls != 1 || result.FinalizationError != nil {
			t.Fatal("independent finalization did not succeed")
		}

		requireSequenceStates(t, result.Steps,
			"operation:not-run",
		)
	})

	t.Run("cleanup deadline failure despite nil return", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		calls := 0

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(context.Context) error {
					return nil
				},
			),
		)

		plan.Finalize = func(cleanup context.Context) error {
			calls++

			// Observe the actual cleanup deadline without sleeping.
			<-cleanup.Done()

			return nil
		}

		result := runWithFinalization(
			t.Context(),
			plan,
			executeOperation,
			clock,
			time.Nanosecond,
		)

		if result.State != StateFailed {
			t.Error("expired cleanup accepted as successful")
		}

		if calls != 1 {
			t.Errorf("finalizer invoked %d times", calls)
		}

		if result.ExecutionError != nil {
			t.Error("cleanup deadline became an execution failure")
		}

		if !errors.Is(
			result.FinalizationError,
			context.DeadlineExceeded,
		) {
			t.Error("cleanup deadline identity lost")
		}

		requireSequenceStates(t, result.Steps,
			"operation:passed",
		)
	})

	t.Run("combined cleanup deadline and technical failure", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		failure := errors.New("cleanup operation failed")

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(context.Context) error {
					return nil
				},
			),
		)

		plan.Finalize = func(cleanup context.Context) error {
			<-cleanup.Done()

			return failure
		}

		result := runWithFinalization(
			t.Context(),
			plan,
			executeOperation,
			clock,
			time.Nanosecond,
		)

		if result.State != StateFailed {
			t.Fatalf("unexpected state: %s", result.State)
		}

		if !errors.Is(result.FinalizationError, failure) ||
			!errors.Is(
				result.FinalizationError,
				context.DeadlineExceeded,
			) {
			t.Fatal("combined cleanup error identities lost")
		}

		if result.ExecutionError != nil {
			t.Fatal("cleanup errors leaked into execution outcome")
		}
	})

	t.Run("cleanup context released after completion", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		var observed context.Context

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(context.Context) error {
					return nil
				},
			),
		)

		plan.Finalize = func(cleanup context.Context) error {
			observed = cleanup
			return nil
		}

		result := runWithFinalization(
			t.Context(),
			plan,
			executeOperation,
			clock,
			finalizationTestBudget,
		)

		if result.State != StatePassed || result.Err() != nil {
			t.Fatalf("valid execution failed: %v", result.Err())
		}

		if observed == nil {
			t.Fatal("finalizer did not receive a cleanup context")
		}

		if !errors.Is(observed.Err(), context.Canceled) {
			t.Fatal("completed cleanup context was not released")
		}
	})

	t.Run("all skipped steps still finalize initiated scenario", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		calls := 0

		plan := sequencePlan(
			sequenceSkip("optional-first"),
			sequenceSkip("optional-second"),
		)

		plan.Finalize = func(context.Context) error {
			calls++
			return nil
		}

		result := runWithFinalization(
			t.Context(),
			plan,
			executeOperation,
			clock,
			finalizationTestBudget,
		)

		if result.State != StatePassed ||
			result.Err() != nil ||
			calls != 1 {
			t.Fatal("initiated skipped scenario did not finalize")
		}

		requireSequenceStates(t, result.Steps,
			"optional-first:skipped",
			"optional-second:skipped",
		)
	})

	t.Run("invalid dependencies prevent finalization", func(t *testing.T) {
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

		var missingContext context.Context

		result := runWithFinalization(
			missingContext,
			plan,
			executeOperation,
			clock,
			finalizationTestBudget,
		)

		if result.State != StateFailed ||
			!errors.Is(result.Err(), errInvalidExecution) {
			t.Error("missing execution context accepted")
		}

		result = runWithFinalization(
			t.Context(),
			plan,
			executeOperation,
			nil,
			finalizationTestBudget,
		)

		if result.State != StateFailed ||
			!errors.Is(result.Err(), errInvalidExecution) {
			t.Error("missing execution clock accepted")
		}

		if clock.reads != 0 {
			t.Error("invalid dependencies initiated timed execution")
		}
	})

	t.Run("cleanup does not modify sequential duration", func(t *testing.T) {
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
			clock.advance(5 * time.Second)
			return nil
		}

		result := runWithFinalization(
			t.Context(),
			plan,
			executeOperation,
			clock,
			finalizationTestBudget,
		)

		if result.State != StatePassed || result.Err() != nil {
			t.Fatalf("valid scenario failed: %v", result.Err())
		}

		requireExecutionDuration(t, "sequential execution",
			result.Elapsed, 3*time.Second)

		requireExecutionDuration(t, "operation",
			result.Steps[0].Elapsed, 3*time.Second)
	})

	t.Run("independent concurrent scenario finalization", func(t *testing.T) {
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

		plan.Finalize = func(ctx context.Context) error {
			finalizations.Add(1)

			return ctx.Err()
		}

		t.Run("independent executions", func(t *testing.T) {
			for index := range executions {
				t.Run(fmt.Sprintf("execution-%d", index), func(t *testing.T) {
					t.Parallel()

					clock := newDeterministicExecutionClock()

					result := runWithFinalization(
						t.Context(),
						plan,
						executeOperation,
						clock,
						finalizationTestBudget,
					)

					if result.State != StatePassed || result.Err() != nil {
						t.Fatalf("independent run failed: %v", result.Err())
					}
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
