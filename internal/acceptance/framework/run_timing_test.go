package framework

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRunFullLifecycleTiming(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	finalized := 0

	plan := sequencePlan(
		sequenceGroup(
			"group",
			sequenceCheck(
				"operation",
				func(context.Context) error {
					clock.advance(3 * time.Second)
					return nil
				},
			),
			sequenceSkip("optional"),
		),
	)

	plan.Finalize = func(context.Context) error {
		finalized++

		clock.advance(5 * time.Second)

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

	if result.State != StatePassed ||
		result.Err() != nil ||
		finalized != 1 {
		t.Fatalf("complete lifecycle failed: %v", result.Err())
	}

	requireSequenceStates(t, result.Steps,
		"group:passed",
		"operation:passed",
		"optional:skipped",
	)

	group := result.Steps[0]

	requireExecutionDuration(t, "complete run",
		result.Elapsed, 8*time.Second)

	requireExecutionDuration(t, "group",
		group.Elapsed, 3*time.Second)

	requireExecutionDuration(t, "operation",
		group.Children[0].Elapsed, 3*time.Second)

	requireExecutionDuration(t, "optional",
		group.Children[1].Elapsed, 0)
}

func TestRunFailedLifecycleTiming(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	executionFailure := errors.New("original execution failure")
	finalizationFailure := errors.New("original finalization failure")

	plan := sequencePlan(
		sequenceCheck(
			"failing",
			func(context.Context) error {
				clock.advance(2 * time.Second)
				return executionFailure
			},
		),
		sequenceSkip("unreached"),
	)

	plan.Finalize = func(context.Context) error {
		clock.advance(4 * time.Second)

		return finalizationFailure
	}

	result := runWithClock(
		t.Context(),
		plan,
		Config{
			FinalizationBudget: time.Minute,
		},
		clock,
	)

	if result.State != StateFailed {
		t.Fatal("failed lifecycle reported as successful")
	}

	if !errors.Is(result.ExecutionError, executionFailure) ||
		!errors.Is(result.FinalizationError, finalizationFailure) ||
		!errors.Is(result.Err(), executionFailure) ||
		!errors.Is(result.Err(), finalizationFailure) {
		t.Fatal("original failure identities lost")
	}

	requireSequenceStates(t, result.Steps,
		"failing:failed",
		"unreached:not-run",
	)

	requireExecutionDuration(t, "failed run",
		result.Elapsed, 6*time.Second)

	requireExecutionDuration(t, "failed operation",
		result.Steps[0].Elapsed, 2*time.Second)

	requireExecutionDuration(t, "unreached",
		result.Steps[1].Elapsed, 0)
}
