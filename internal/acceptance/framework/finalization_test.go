package framework

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

const finalizationTestBudget = time.Minute

type finalizationContextKey struct{}

func TestScenarioFinalizationSuccess(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	var observed []string

	ctx, cancel := context.WithTimeout(
		context.WithValue(
			t.Context(),
			finalizationContextKey{},
			"scenario-value",
		),
		30*time.Second,
	)
	defer cancel()

	executionDeadline, _ := ctx.Deadline()

	plan := sequencePlan(
		sequenceCheck(
			"first",
			func(context.Context) error {
				observed = append(observed, "first")
				return nil
			},
		),
		sequenceCheck(
			"second",
			func(context.Context) error {
				observed = append(observed, "second")
				return nil
			},
		),
	)

	before := time.Now()

	plan.Finalize = func(cleanup context.Context) error {
		observed = append(observed, "finalize")

		if cleanup.Err() != nil {
			t.Error("finalization context already cancelled")
		}

		if cleanup.Value(finalizationContextKey{}) != "scenario-value" {
			t.Error("scenario context value not preserved")
		}

		deadline, bounded := cleanup.Deadline()

		if !bounded {
			t.Error("finalization context is unbounded")
		}

		if !deadline.After(executionDeadline) {
			t.Error("finalization inherited execution deadline")
		}

		if deadline.Before(before.Add(finalizationTestBudget)) ||
			deadline.After(time.Now().Add(finalizationTestBudget)) {
			t.Error("declared finalization budget not preserved")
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

	if result.State != StatePassed || result.Err() != nil {
		t.Fatalf("valid scenario failed: %v", result.Err())
	}

	expected := []string{"first", "second", "finalize"}

	if !slices.Equal(observed, expected) {
		t.Fatalf("unexpected execution order: %v", observed)
	}

	if result.FinalizationError != nil {
		t.Fatal("successful finalization produced an error")
	}
}

func TestScenarioFinalizationCombinedFailure(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	executionFailure := errors.New("original execution failure")
	finalizationFailure := errors.New("original cleanup failure")

	calls := 0

	plan := sequencePlan(
		sequenceCheck(
			"failing",
			func(context.Context) error {
				return executionFailure
			},
		),
		sequenceCheck(
			"unreached",
			func(context.Context) error {
				t.Error("operation executed after failure")
				return nil
			},
		),
	)

	plan.Finalize = func(context.Context) error {
		calls++
		return finalizationFailure
	}

	result := runWithFinalization(
		t.Context(),
		plan,
		executeOperation,
		clock,
		finalizationTestBudget,
	)

	if result.State != StateFailed {
		t.Fatalf("unexpected state: %s", result.State)
	}

	if calls != 1 {
		t.Errorf("finalizer invoked %d times", calls)
	}

	if !errors.Is(result.ExecutionError, executionFailure) {
		t.Error("original execution failure lost")
	}

	if !errors.Is(result.FinalizationError, finalizationFailure) {
		t.Error("original finalization failure lost")
	}

	if !errors.Is(result.Err(), executionFailure) ||
		!errors.Is(result.Err(), finalizationFailure) {
		t.Error("combined error identities not preserved")
	}

	requireSequenceStates(t, result.Steps,
		"failing:failed",
		"unreached:not-run",
	)
}

func TestScenarioFinalizationCancellation(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)

	cause := errors.New("scenario cancellation")

	calls := 0

	plan := sequencePlan(
		sequenceCheck(
			"cancelled",
			func(context.Context) error {
				cancel(cause)
				return nil
			},
		),
		sequenceSkip("unreached"),
	)

	plan.Finalize = func(cleanup context.Context) error {
		calls++

		if cleanup.Err() != nil {
			t.Error("finalization inherited execution cancellation")
		}

		if _, bounded := cleanup.Deadline(); !bounded {
			t.Error("finalization context has no deadline")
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

	if result.State != StateCancelled {
		t.Fatalf("cancellation reclassified: %s", result.State)
	}

	if calls != 1 {
		t.Errorf("finalizer invoked %d times", calls)
	}

	if !errors.Is(result.Err(), context.Canceled) ||
		!errors.Is(result.Err(), cause) {
		t.Error("original cancellation identities lost")
	}

	if result.FinalizationError != nil {
		t.Error("successful cleanup produced a finalization error")
	}

	requireSequenceStates(t, result.Steps,
		"cancelled:cancelled",
		"unreached:not-run",
	)
}

func TestScenarioFinalizationOnlyFailure(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	failure := errors.New("mandatory cleanup failed")

	calls := 0

	plan := sequencePlan(
		sequenceCheck(
			"passed",
			func(context.Context) error {
				return nil
			},
		),
	)

	plan.Finalize = func(context.Context) error {
		calls++
		return failure
	}

	result := runWithFinalization(
		t.Context(),
		plan,
		executeOperation,
		clock,
		finalizationTestBudget,
	)

	if result.State != StateFailed {
		t.Error("successful operation hid finalization failure")
	}

	if calls != 1 {
		t.Errorf("finalizer invoked %d times", calls)
	}

	if result.ExecutionError != nil {
		t.Error("finalization failure became an execution failure")
	}

	if !errors.Is(result.FinalizationError, failure) ||
		!errors.Is(result.Err(), failure) {
		t.Error("cleanup error identity not preserved")
	}

	requireSequenceStates(t, result.Steps,
		"passed:passed",
	)
}

func TestScenarioFinalizationPreCancelled(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	executed := 0
	finalized := 0

	plan := sequencePlan(
		sequenceCheck(
			"unreached",
			func(context.Context) error {
				executed++
				return nil
			},
		),
	)

	plan.Finalize = func(cleanup context.Context) error {
		finalized++

		if cleanup.Err() != nil {
			t.Error("cleanup context already cancelled")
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

	if result.State != StateCancelled ||
		!errors.Is(result.Err(), context.Canceled) {
		t.Fatal("pre-existing cancellation lost")
	}

	if executed != 0 {
		t.Error("operation executed after cancellation")
	}

	if finalized != 1 {
		t.Errorf("finalizer invoked %d times", finalized)
	}

	requireSequenceStates(t, result.Steps,
		"unreached:not-run",
	)
}

func TestScenarioFinalizationInvalidBudget(t *testing.T) {
	t.Parallel()

	for _, budget := range []time.Duration{
		0,
		-time.Second,
	} {
		clock := newDeterministicExecutionClock()

		executed := 0
		finalized := 0

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(context.Context) error {
					executed++
					return nil
				},
			),
		)

		plan.Finalize = func(context.Context) error {
			finalized++
			return nil
		}

		result := runWithFinalization(
			t.Context(),
			plan,
			executeOperation,
			clock,
			budget,
		)

		if result.State != StateFailed ||
			!errors.Is(result.Err(), errInvalidExecution) {
			t.Errorf("invalid finalization budget accepted: %s", budget)
		}

		if executed != 0 || finalized != 0 {
			t.Error("invalid budget initiated scenario execution")
		}

		if clock.reads != 0 {
			t.Error("invalid budget initiated timed execution")
		}

		if len(result.Steps) != 0 || result.Elapsed != 0 {
			t.Error("invalid budget produced execution results")
		}
	}
}

func TestScenarioFinalizationControls(t *testing.T) {
	t.Parallel()

	t.Run("optional finalizer", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(context.Context) error {
					clock.advance(time.Second)
					return nil
				},
			),
		)

		result := runWithFinalization(
			t.Context(),
			plan,
			executeOperation,
			clock,
			0,
		)

		if result.State != StatePassed || result.Err() != nil {
			t.Fatalf("optional finalizer became mandatory: %v", result.Err())
		}

		requireExecutionDuration(t, "run",
			result.Elapsed, time.Second)
	})

	t.Run("invalid plan does not finalize", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		plan := Plan{
			Finalize: func(context.Context) error {
				t.Error("invalid plan invoked finalizer")
				return nil
			},
		}

		result := runWithFinalization(
			t.Context(),
			plan,
			executeOperation,
			clock,
			finalizationTestBudget,
		)

		if result.State != StateFailed ||
			!errors.Is(result.Err(), ErrInvalidPlan) {
			t.Fatal("invalid plan accepted")
		}

		if clock.reads != 0 {
			t.Fatal("invalid plan initiated execution")
		}
	})

	t.Run("invalid execution dependencies do not finalize", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(context.Context) error {
					t.Error("unexpected operation")
					return nil
				},
			),
		)

		plan.Finalize = func(context.Context) error {
			t.Error("invalid execution invoked finalizer")
			return nil
		}

		result := runWithFinalization(
			t.Context(),
			plan,
			nil,
			clock,
			finalizationTestBudget,
		)

		if result.State != StateFailed ||
			!errors.Is(result.Err(), errInvalidExecution) {
			t.Fatal("invalid execution dependencies accepted")
		}

		if clock.reads != 0 {
			t.Fatal("invalid dependencies initiated execution")
		}
	})
}
