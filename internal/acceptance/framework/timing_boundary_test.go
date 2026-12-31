package framework

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// incrementingExecutionClock makes framework time acquisition measurable
// without depending on real execution speed.
type incrementingExecutionClock struct {
	current   time.Time
	increment time.Duration
	reads     int
}

func (c *incrementingExecutionClock) Now() time.Time {
	current := c.current

	c.current = c.current.Add(c.increment)
	c.reads++

	return current
}

func TestExecutionTimingBoundary(t *testing.T) {
	t.Parallel()

	t.Run("zero elapsed operation", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		plan := sequencePlan(
			sequenceCheck(
				"instant",
				func(context.Context) error {
					return nil
				},
			),
			sequenceSkip("optional"),
		)

		result := runSequentialWithClock(
			t.Context(), plan, executeOperation, clock,
		)

		if result.State != StatePassed || result.Err() != nil {
			t.Fatalf("zero elapsed execution failed: %v", result.Err())
		}

		requireSequenceStates(t, result.Steps,
			"instant:passed",
			"optional:skipped",
		)

		requireExecutionDuration(t, "run", result.Elapsed, 0)
		requireExecutionDuration(t, "instant", result.Steps[0].Elapsed, 0)
		requireExecutionDuration(t, "optional", result.Steps[1].Elapsed, 0)
	})

	t.Run("hierarchical duration includes framework overhead", func(t *testing.T) {
		clock := &incrementingExecutionClock{
			current:   time.Unix(0, 0),
			increment: time.Second,
		}

		plan := sequencePlan(
			sequenceGroup(
				"group",
				sequenceCheck(
					"operation",
					func(context.Context) error {
						return nil
					},
				),
				sequenceSkip("optional"),
			),
		)

		result := runSequentialWithClock(
			t.Context(), plan, executeOperation, clock,
		)

		if result.State != StatePassed || result.Err() != nil {
			t.Fatalf("hierarchical execution failed: %v", result.Err())
		}

		requireSequenceStates(t, result.Steps,
			"group:passed",
			"operation:passed",
			"optional:skipped",
		)

		group := result.Steps[0]

		requireExecutionDuration(t, "run",
			result.Elapsed, 5*time.Second)

		requireExecutionDuration(t, "group",
			group.Elapsed, 3*time.Second)

		requireExecutionDuration(t, "operation",
			group.Children[0].Elapsed, time.Second)

		requireExecutionDuration(t, "skipped",
			group.Children[1].Elapsed, 0)

		if clock.reads != 6 {
			t.Fatalf("unexpected time acquisition count: %d", clock.reads)
		}
	})

	t.Run("skipped operations do not acquire time", func(t *testing.T) {
		clock := &incrementingExecutionClock{
			current:   time.Unix(0, 0),
			increment: time.Second,
		}

		plan := sequencePlan(
			sequenceSkip("first"),
			sequenceSkip("second"),
			sequenceSkip("third"),
		)

		result := runSequentialWithClock(
			t.Context(), plan, executeOperation, clock,
		)

		if result.State != StatePassed || result.Err() != nil {
			t.Fatalf("skipped sequence failed: %v", result.Err())
		}

		requireSequenceStates(t, result.Steps,
			"first:skipped",
			"second:skipped",
			"third:skipped",
		)

		for _, step := range result.Steps {
			requireExecutionDuration(t, step.ID, step.Elapsed, 0)
		}

		if clock.reads != 2 {
			t.Fatalf("skipped steps acquired time: %d reads", clock.reads)
		}

		requireExecutionDuration(t, "run", result.Elapsed, time.Second)
	})

	t.Run("cancelled before execution", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		plan := sequencePlan(
			sequenceGroup(
				"group",
				sequenceCheck(
					"operation",
					func(context.Context) error {
						t.Error("operation executed after cancellation")
						return nil
					},
				),
			),
			sequenceSkip("optional"),
		)

		result := runSequentialWithClock(
			ctx, plan, executeOperation, clock,
		)

		if result.State != StateCancelled ||
			!errors.Is(result.Err(), context.Canceled) {
			t.Fatal("cancellation semantics changed")
		}

		requireSequenceStates(t, result.Steps,
			"group:not-run",
			"operation:not-run",
			"optional:not-run",
		)

		requireExecutionDuration(t, "run",
			result.Elapsed, 0)

		requireExecutionDuration(t, "group",
			result.Steps[0].Elapsed, 0)

		requireExecutionDuration(t, "operation",
			result.Steps[0].Children[0].Elapsed, 0)

		requireExecutionDuration(t, "optional",
			result.Steps[1].Elapsed, 0)

		if clock.reads != 2 {
			t.Fatalf("unreached steps acquired time: %d reads", clock.reads)
		}
	})

	t.Run("invalid dependencies do not acquire time", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(context.Context) error {
					t.Error("unexpected operation execution")
					return nil
				},
			),
		)

		var ctx context.Context

		result := runSequentialWithClock(
			ctx, plan, executeOperation, clock,
		)

		if result.State != StateFailed ||
			!errors.Is(result.Err(), errInvalidExecution) {
			t.Fatal("missing context accepted")
		}

		result = runSequentialWithClock(
			t.Context(), plan, nil, clock,
		)

		if result.State != StateFailed ||
			!errors.Is(result.Err(), errInvalidExecution) {
			t.Fatal("missing executor accepted")
		}

		if clock.reads != 0 {
			t.Fatal("invalid execution acquired time")
		}
	})

	t.Run("backward clock movement", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		plan := sequencePlan(
			sequenceGroup(
				"group",
				sequenceCheck(
					"operation",
					func(context.Context) error {
						clock.advance(-time.Hour)
						return nil
					},
				),
			),
		)

		result := runSequentialWithClock(
			t.Context(), plan, executeOperation, clock,
		)

		if result.State != StatePassed || result.Err() != nil {
			t.Fatalf("clock movement changed outcome: %v", result.Err())
		}

		requireSequenceStates(t, result.Steps,
			"group:passed",
			"operation:passed",
		)

		requireExecutionDuration(t, "run", result.Elapsed, 0)

		requireExecutionDuration(t, "group",
			result.Steps[0].Elapsed, 0)

		requireExecutionDuration(t, "operation",
			result.Steps[0].Children[0].Elapsed, 0)
	})

	t.Run("deadline failure retains elapsed time", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		failure := fmt.Errorf(
			"technical operation deadline: %w",
			context.DeadlineExceeded,
		)

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(context.Context) error {
					clock.advance(3 * time.Second)
					return failure
				},
			),
			sequenceSkip("unreached"),
		)

		result := runSequentialWithClock(
			t.Context(), plan, executeOperation, clock,
		)

		if result.State != StateFailed ||
			!errors.Is(result.Err(), failure) ||
			!errors.Is(result.Err(), context.DeadlineExceeded) {
			t.Fatal("deadline failure identities lost")
		}

		requireSequenceStates(t, result.Steps,
			"operation:failed",
			"unreached:not-run",
		)

		requireExecutionDuration(t, "run",
			result.Elapsed, 3*time.Second)

		requireExecutionDuration(t, "operation",
			result.Steps[0].Elapsed, 3*time.Second)

		requireExecutionDuration(t, "unreached",
			result.Steps[1].Elapsed, 0)
	})

	t.Run("operation context deadline remains unchanged", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
		defer cancel()

		expectedDeadline, expectedBounded := ctx.Deadline()

		plan := sequencePlan(
			sequenceCheck(
				"operation",
				func(actual context.Context) error {
					deadline, bounded := actual.Deadline()

					if deadline != expectedDeadline ||
						bounded != expectedBounded {
						t.Fatal("timing modified execution deadline")
					}

					clock.advance(2 * time.Hour)

					return actual.Err()
				},
			),
		)

		result := runSequentialWithClock(
			ctx, plan, executeOperation, clock,
		)

		if result.State != StatePassed || result.Err() != nil {
			t.Fatalf("descriptive clock affected execution: %v", result.Err())
		}

		requireExecutionDuration(t, "run",
			result.Elapsed, 2*time.Hour)

		requireExecutionDuration(t, "operation",
			result.Steps[0].Elapsed, 2*time.Hour)
	})

	t.Run("independent concurrent execution clocks", func(t *testing.T) {
		for index := range 8 {
			t.Run(fmt.Sprintf("execution-%d", index), func(t *testing.T) {
				t.Parallel()

				clock := newDeterministicExecutionClock()
				expected := time.Duration(index+1) * time.Second

				plan := sequencePlan(
					sequenceCheck(
						"operation",
						func(context.Context) error {
							clock.advance(expected)
							return nil
						},
					),
				)

				result := runSequentialWithClock(
					t.Context(), plan, executeOperation, clock,
				)

				if result.State != StatePassed || result.Err() != nil {
					t.Fatalf("independent execution failed: %v", result.Err())
				}

				requireExecutionDuration(t, "run",
					result.Elapsed, expected)

				requireExecutionDuration(t, "operation",
					result.Steps[0].Elapsed, expected)
			})
		}
	})
}
