package framework

import (
	"context"
	"errors"
	"testing"
	"time"
)

// deterministicExecutionClock advances only when explicitly instructed.
// It does not create timers or depend on real execution speed.
type deterministicExecutionClock struct {
	current time.Time
	reads   int
}

func newDeterministicExecutionClock() *deterministicExecutionClock {
	return &deterministicExecutionClock{
		current: time.Date(
			2030, time.January, 1,
			0, 0, 0, 0,
			time.UTC,
		),
	}
}

func (c *deterministicExecutionClock) Now() time.Time {
	c.reads++

	return c.current
}

func (c *deterministicExecutionClock) advance(duration time.Duration) {
	c.current = c.current.Add(duration)
}

func requireExecutionDuration(
	t *testing.T,
	name string,
	actual time.Duration,
	expected time.Duration,
) {
	t.Helper()

	if actual != expected {
		t.Errorf(
			"%s duration: got %s, want %s",
			name,
			actual,
			expected,
		)
	}
}

func TestExecutionTimingHierarchy(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	plan := sequencePlan(
		sequenceCheck(
			"first",
			func(context.Context) error {
				clock.advance(2 * time.Second)
				return nil
			},
		),
		sequenceGroup(
			"group",
			Step{
				ID:    "waiting",
				Title: "Waiting operation",
				Operation: func(_ context.Context, progress Progress) error {
					clock.advance(time.Second)

					if err := progress.Wait(WaitObservation{
						Message: "Waiting for dependency",
					}); err != nil {
						return err
					}

					clock.advance(2 * time.Second)

					return progress.Resume()
				},
			},
			sequenceSkip("optional"),
			sequenceGroup(
				"nested",
				sequenceCheck(
					"last",
					func(context.Context) error {
						clock.advance(5 * time.Second)
						return nil
					},
				),
			),
		),
	)

	result := runSequentialWithClock(
		t.Context(),
		plan,
		executeOperation,
		clock,
	)

	if result.State != StatePassed || result.Err() != nil {
		t.Fatalf("valid execution failed: %v", result.Err())
	}

	requireSequenceStates(t, result.Steps,
		"first:passed",
		"group:passed",
		"waiting:passed",
		"optional:skipped",
		"nested:passed",
		"last:passed",
	)

	group := result.Steps[1]
	nested := group.Children[2]

	requireExecutionDuration(t, "run",
		result.Elapsed, 10*time.Second)

	requireExecutionDuration(t, "first",
		result.Steps[0].Elapsed, 2*time.Second)

	requireExecutionDuration(t, "group",
		group.Elapsed, 8*time.Second)

	requireExecutionDuration(t, "waiting",
		group.Children[0].Elapsed, 3*time.Second)

	requireExecutionDuration(t, "skipped",
		group.Children[1].Elapsed, 0)

	requireExecutionDuration(t, "nested",
		nested.Elapsed, 5*time.Second)

	requireExecutionDuration(t, "last",
		nested.Children[0].Elapsed, 5*time.Second)
}

func TestExecutionTimingFailure(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	failure := errors.New("original technical failure")

	plan := sequencePlan(
		sequenceCheck(
			"first",
			func(context.Context) error {
				clock.advance(2 * time.Second)
				return nil
			},
		),
		sequenceGroup(
			"group",
			sequenceCheck(
				"failing",
				func(context.Context) error {
					clock.advance(4 * time.Second)
					return failure
				},
			),
			sequenceGroup(
				"unreached-group",
				sequenceCheck(
					"unreached-child",
					func(context.Context) error {
						t.Error("operation executed after failure")
						return nil
					},
				),
			),
		),
		sequenceSkip("unreached-optional"),
	)

	result := runSequentialWithClock(
		t.Context(),
		plan,
		executeOperation,
		clock,
	)

	if result.State != StateFailed ||
		!errors.Is(result.Err(), failure) {
		t.Fatalf("technical failure not preserved: %v", result.Err())
	}

	requireSequenceStates(t, result.Steps,
		"first:passed",
		"group:failed",
		"failing:failed",
		"unreached-group:not-run",
		"unreached-child:not-run",
		"unreached-optional:not-run",
	)

	group := result.Steps[1]
	unreached := group.Children[1]

	requireExecutionDuration(t, "run",
		result.Elapsed, 6*time.Second)

	requireExecutionDuration(t, "first",
		result.Steps[0].Elapsed, 2*time.Second)

	requireExecutionDuration(t, "failed group",
		group.Elapsed, 4*time.Second)

	requireExecutionDuration(t, "failed operation",
		group.Children[0].Elapsed, 4*time.Second)

	requireExecutionDuration(t, "unreached group",
		unreached.Elapsed, 0)

	requireExecutionDuration(t, "unreached child",
		unreached.Children[0].Elapsed, 0)

	requireExecutionDuration(t, "unreached optional",
		result.Steps[2].Elapsed, 0)
}

func TestExecutionTimingCancellation(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)

	cause := errors.New("original cancellation cause")

	plan := sequencePlan(
		sequenceGroup(
			"group",
			Step{
				ID:    "waiting",
				Title: "Cancelled waiting operation",
				Operation: func(_ context.Context, progress Progress) error {
					if err := progress.Wait(WaitObservation{
						Message: "Waiting for dependency",
					}); err != nil {
						return err
					}

					clock.advance(7 * time.Second)

					cancel(cause)

					return nil
				},
			},
			sequenceSkip("unreached"),
		),
	)

	result := runSequentialWithClock(
		ctx,
		plan,
		executeOperation,
		clock,
	)

	if result.State != StateCancelled {
		t.Fatalf("unexpected state: %s", result.State)
	}

	if !errors.Is(result.Err(), context.Canceled) ||
		!errors.Is(result.Err(), cause) {
		t.Fatal("cancellation identities lost")
	}

	if errors.Is(result.Err(), ErrInvalidProgress) {
		t.Fatal("cancellation became a progress violation")
	}

	requireSequenceStates(t, result.Steps,
		"group:cancelled",
		"waiting:cancelled",
		"unreached:not-run",
	)

	group := result.Steps[0]

	requireExecutionDuration(t, "cancelled run",
		result.Elapsed, 7*time.Second)

	requireExecutionDuration(t, "cancelled group",
		group.Elapsed, 7*time.Second)

	requireExecutionDuration(t, "cancelled waiting step",
		group.Children[0].Elapsed, 7*time.Second)

	requireExecutionDuration(t, "unreached step",
		group.Children[1].Elapsed, 0)
}

func TestExecutionTimingMissingClock(t *testing.T) {
	t.Parallel()

	calls := 0

	plan := sequencePlan(
		sequenceCheck(
			"check",
			func(context.Context) error {
				calls++
				return nil
			},
		),
	)

	result := runSequentialWithClock(
		t.Context(),
		plan,
		executeOperation,
		nil,
	)

	if result.State != StateFailed ||
		!errors.Is(result.Err(), errInvalidExecution) {
		t.Error("missing execution clock accepted")
	}

	if calls != 0 {
		t.Error("operation executed without an execution clock")
	}

	if len(result.Steps) != 0 || result.Elapsed != 0 {
		t.Error("invalid execution produced timed step results")
	}
}

func TestExecutionTimingControls(t *testing.T) {
	t.Parallel()

	t.Run("invalid plan does not acquire time", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		result := runSequentialWithClock(
			t.Context(),
			Plan{},
			executeOperation,
			clock,
		)

		if result.State != StateFailed ||
			!errors.Is(result.Err(), ErrInvalidPlan) {
			t.Fatal("invalid plan accepted")
		}

		if clock.reads != 0 ||
			result.Elapsed != 0 ||
			len(result.Steps) != 0 {
			t.Fatal("invalid plan entered timed execution")
		}
	})

	t.Run("native execution remains available", func(t *testing.T) {
		calls := 0

		result := runSequential(
			t.Context(),
			sequencePlan(
				sequenceCheck(
					"check",
					func(context.Context) error {
						calls++
						return nil
					},
				),
			),
			executeOperation,
		)

		if result.State != StatePassed ||
			result.Err() != nil ||
			calls != 1 {
			t.Fatal("native sequential execution contract changed")
		}

		if result.Elapsed < 0 || result.Steps[0].Elapsed < 0 {
			t.Fatal("negative execution duration")
		}
	})
}
