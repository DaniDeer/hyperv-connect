package framework

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func TestSequentialBoundary(t *testing.T) {
	t.Parallel()

	t.Run("missing execution context", func(t *testing.T) {
		var ctx context.Context

		plan := sequencePlan(
			sequenceCheck("first", func(context.Context) error {
				t.Error("unexpected operation")
				return nil
			}),
		)

		result := runSequential(ctx, plan, invokeSequenceCheck)

		if result.State != StateFailed ||
			!errors.Is(result.Err(), errInvalidExecution) {
			t.Fatal("missing execution context not rejected")
		}
	})

	t.Run("missing operation executor", func(t *testing.T) {
		plan := sequencePlan(
			sequenceCheck("first", func(context.Context) error {
				t.Error("unexpected operation")
				return nil
			}),
		)

		result := runSequential(context.Background(), plan, nil)

		if result.State != StateFailed ||
			!errors.Is(result.Err(), errInvalidExecution) {
			t.Fatal("missing operation executor not rejected")
		}
	})

	t.Run("cancellation despite successful operation return", func(t *testing.T) {
		cause := errors.New("acceptance interrupted")

		ctx, cancel := context.WithCancelCause(context.Background())
		defer cancel(nil)

		plan := sequencePlan(
			sequenceCheck("first", func(context.Context) error {
				cancel(cause)
				return nil
			}),
			sequenceCheck("second", func(context.Context) error {
				t.Error("operation executed after cancellation")
				return nil
			}),
		)

		result := runSequential(ctx, plan, invokeSequenceCheck)

		if result.State != StateCancelled {
			t.Fatalf("unexpected state: %s", result.State)
		}

		if !errors.Is(result.Err(), context.Canceled) ||
			!errors.Is(result.Err(), cause) {
			t.Fatal("cancellation identities lost")
		}

		requireSequenceStates(t, result.Steps,
			"first:cancelled",
			"second:not-run",
		)
	})

	t.Run("operation returns cancellation cause", func(t *testing.T) {
		cause := errors.New("explicit cancellation cause")

		ctx, cancel := context.WithCancelCause(context.Background())
		defer cancel(nil)

		plan := sequencePlan(
			sequenceCheck("first", func(actual context.Context) error {
				cancel(cause)
				return context.Cause(actual)
			}),
		)

		result := runSequential(ctx, plan, invokeSequenceCheck)

		if result.State != StateCancelled {
			t.Fatalf("unexpected state: %s", result.State)
		}

		if !errors.Is(result.Err(), context.Canceled) ||
			!errors.Is(result.Err(), cause) {
			t.Fatal("explicit cancellation cause lost")
		}
	})

	t.Run("combined technical failure and cancellation", func(t *testing.T) {
		failure := errors.New("technical failure")
		cause := errors.New("concurrent cancellation")

		ctx, cancel := context.WithCancelCause(context.Background())
		defer cancel(nil)

		plan := sequencePlan(
			sequenceCheck("first", func(context.Context) error {
				cancel(cause)
				return failure
			}),
			sequenceSkip("optional"),
		)

		result := runSequential(ctx, plan, invokeSequenceCheck)

		if result.State != StateFailed {
			t.Fatalf("technical failure reclassified: %s", result.State)
		}

		for _, expected := range []error{
			failure,
			cause,
			context.Canceled,
		} {
			if !errors.Is(result.Err(), expected) {
				t.Errorf("error identity lost: %v", expected)
			}
		}

		requireSequenceStates(t, result.Steps,
			"first:failed",
			"optional:not-run",
		)
	})

	t.Run("expired execution deadline", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(
			context.Background(),
			time.Unix(1, 0),
		)
		defer cancel()

		plan := sequencePlan(
			sequenceGroup(
				"group",
				sequenceCheck("first", func(context.Context) error {
					t.Error("operation executed after deadline")
					return nil
				}),
			),
		)

		result := runSequential(ctx, plan, invokeSequenceCheck)

		if result.State != StateFailed {
			t.Fatalf("deadline failure not classified: %s", result.State)
		}

		if !errors.Is(result.Err(), context.DeadlineExceeded) {
			t.Fatal("deadline failure identity lost")
		}

		requireSequenceStates(t, result.Steps,
			"group:not-run",
			"first:not-run",
		)
	})

	t.Run("operation deadline failure", func(t *testing.T) {
		plan := sequencePlan(
			sequenceCheck("first", func(context.Context) error {
				return fmt.Errorf(
					"operation timeout: %w",
					context.DeadlineExceeded,
				)
			}),
			sequenceCheck("second", func(context.Context) error {
				t.Error("operation executed after deadline failure")
				return nil
			}),
		)

		result := runSequential(
			context.Background(),
			plan,
			invokeSequenceCheck,
		)

		if result.State != StateFailed {
			t.Fatalf("deadline failure not classified: %s", result.State)
		}

		if !errors.Is(result.Err(), context.DeadlineExceeded) {
			t.Fatal("operation deadline identity lost")
		}

		requireSequenceStates(t, result.Steps,
			"first:failed",
			"second:not-run",
		)
	})

	t.Run("operation cancellation", func(t *testing.T) {
		plan := sequencePlan(
			sequenceCheck("first", func(context.Context) error {
				return context.Canceled
			}),
			sequenceSkip("optional"),
		)

		result := runSequential(
			context.Background(),
			plan,
			invokeSequenceCheck,
		)

		if result.State != StateCancelled {
			t.Fatalf("operation cancellation lost: %s", result.State)
		}

		if !errors.Is(result.Err(), context.Canceled) {
			t.Fatal("operation cancellation identity lost")
		}

		requireSequenceStates(t, result.Steps,
			"first:cancelled",
			"optional:not-run",
		)
	})

	t.Run("cyclic plan rejected before execution", func(t *testing.T) {
		steps := make([]Step, 1)

		steps[0] = Step{
			ID:       "cycle",
			Title:    "Cyclic group",
			Children: steps,
		}

		result := runSequential(
			context.Background(),
			sequencePlan(steps...),
			func(context.Context, Step) error {
				t.Error("invalid plan executed")
				return nil
			},
		)

		if result.State != StateFailed ||
			!errors.Is(result.Err(), ErrInvalidPlan) {
			t.Fatal("cyclic plan not rejected")
		}

		if len(result.Steps) != 0 {
			t.Fatal("cyclic plan produced step results")
		}
	})

	t.Run("maximum nesting depth", func(t *testing.T) {
		calls := 0

		step := sequenceCheck(
			"operation",
			func(context.Context) error {
				calls++
				return nil
			},
		)

		for level := 1; level < 16; level++ {
			step = sequenceGroup(
				fmt.Sprintf("group-%d", level),
				step,
			)
		}

		result := runSequential(
			context.Background(),
			sequencePlan(step),
			invokeSequenceCheck,
		)

		if result.State != StatePassed || result.Err() != nil {
			t.Fatalf("valid nested plan failed: %v", result.Err())
		}

		if calls != 1 {
			t.Fatalf("unexpected invocation count: %d", calls)
		}

		if actual := len(sequenceStates(result.Steps)); actual != 16 {
			t.Fatalf("unexpected result depth: %d", actual)
		}
	})

	t.Run("maximum step count", func(t *testing.T) {
		calls := 0
		steps := make([]Step, 1024)

		for index := range steps {
			steps[index] = sequenceCheck(
				fmt.Sprintf("operation-%d", index),
				func(context.Context) error {
					calls++
					return nil
				},
			)
		}

		result := runSequential(
			context.Background(),
			sequencePlan(steps...),
			invokeSequenceCheck,
		)

		if result.State != StatePassed || result.Err() != nil {
			t.Fatalf("maximum-sized plan failed: %v", result.Err())
		}

		if calls != 1024 || len(result.Steps) != 1024 {
			t.Fatal("maximum-sized plan executed incompletely")
		}
	})

	t.Run("independent result snapshots", func(t *testing.T) {
		plan := sequencePlan(
			sequenceGroup(
				"group",
				sequenceCheck("first", func(context.Context) error {
					return nil
				}),
			),
		)

		first := runSequential(
			context.Background(),
			plan,
			invokeSequenceCheck,
		)

		requireSequenceStates(t, first.Steps,
			"group:passed",
			"first:passed",
		)

		first.Steps[0].ID = "modified-group"
		first.Steps[0].Children[0].ID = "modified-child"

		second := runSequential(
			context.Background(),
			plan,
			invokeSequenceCheck,
		)

		requireSequenceStates(t, second.Steps,
			"group:passed",
			"first:passed",
		)

		if plan.Steps[0].ID != "group" ||
			plan.Steps[0].Children[0].ID != "first" {
			t.Fatal("result modification changed declared plan")
		}
	})

	t.Run("concurrent executions", func(t *testing.T) {
		var calls atomic.Int32

		plan := sequencePlan(
			sequenceGroup(
				"group",
				sequenceCheck("first", func(context.Context) error {
					calls.Add(1)
					return nil
				}),
			),
		)

		t.Run("independent runs", func(t *testing.T) {
			for index := range 8 {
				t.Run(fmt.Sprintf("execution-%d", index), func(t *testing.T) {
					t.Parallel()

					result := runSequential(
						context.Background(),
						plan,
						invokeSequenceCheck,
					)

					if result.State != StatePassed || result.Err() != nil {
						t.Fatalf("independent run failed: %v", result.Err())
					}

					requireSequenceStates(t, result.Steps,
						"group:passed",
						"first:passed",
					)
				})
			}
		})

		if actual := calls.Load(); actual != 8 {
			t.Fatalf("unexpected invocation count: %d", actual)
		}
	})
}
