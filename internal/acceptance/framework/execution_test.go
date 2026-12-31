package framework

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func sequencePlan(steps ...Step) Plan {
	return Plan{
		ID:    "sequence",
		Title: "Sequential acceptance",
		Steps: steps,
	}
}

func sequenceCheck(
	id string,
	check func(context.Context) error,
) Step {
	return Step{
		ID:        id,
		Title:     "Technical check",
		Operation: Check(check),
	}
}

func sequenceGroup(id string, children ...Step) Step {
	return Step{
		ID:       id,
		Title:    "Acceptance group",
		Children: children,
	}
}

func sequenceSkip(id string) Step {
	return Step{
		ID:         id,
		Title:      "Optional check",
		SkipReason: "Not applicable",
	}
}

// invokeSequenceCheck supplies the independent synchronous
// leaf execution fixture for framework-independent checks.
func invokeSequenceCheck(ctx context.Context, step Step) error {
	return step.Operation(ctx, nil)
}

func sequenceStates(results []StepResult) []string {
	var states []string

	for _, result := range results {
		states = append(
			states,
			result.ID+":"+string(result.State),
		)

		states = append(
			states,
			sequenceStates(result.Children)...,
		)
	}

	return states
}

func requireSequenceStates(
	t *testing.T,
	results []StepResult,
	expected ...string,
) {
	t.Helper()

	actual := sequenceStates(results)

	if !slices.Equal(actual, expected) {
		t.Fatalf(
			"unexpected result sequence:\ngot:  %v\nwant: %v",
			actual,
			expected,
		)
	}
}

func TestSequentialOrder(t *testing.T) {
	t.Parallel()

	var observed []string

	check := func(id string) Step {
		return sequenceCheck(
			id,
			func(context.Context) error {
				observed = append(observed, id)
				return nil
			},
		)
	}

	plan := sequencePlan(
		check("first"),
		sequenceGroup(
			"group",
			check("second"),
			sequenceGroup(
				"nested",
				check("third"),
				sequenceSkip("optional"),
			),
			check("fourth"),
		),
		check("fifth"),
	)

	result := runSequential(
		context.Background(),
		plan,
		invokeSequenceCheck,
	)

	if result.State != StatePassed || result.Err() != nil {
		t.Fatalf(
			"valid sequence did not pass: %s, %v",
			result.State,
			result.Err(),
		)
	}

	if result.PlanID != plan.ID {
		t.Fatal("plan identity not preserved")
	}

	expected := []string{
		"first",
		"second",
		"third",
		"fourth",
		"fifth",
	}

	if !slices.Equal(observed, expected) {
		t.Fatalf(
			"unexpected execution order: %v",
			observed,
		)
	}

	requireSequenceStates(t, result.Steps,
		"first:passed",
		"group:passed",
		"second:passed",
		"nested:passed",
		"third:passed",
		"optional:skipped",
		"fourth:passed",
		"fifth:passed",
	)
}

func TestSequentialFailure(t *testing.T) {
	t.Parallel()

	failure := errors.New("original technical failure")

	var observed []string

	check := func(id string, outcome error) Step {
		return sequenceCheck(
			id,
			func(context.Context) error {
				observed = append(observed, id)
				return outcome
			},
		)
	}

	plan := sequencePlan(
		check("first", nil),
		sequenceGroup(
			"group",
			check("failing", failure),
			sequenceGroup(
				"unreached-group",
				check("unreached-child", nil),
			),
			sequenceSkip("unreached-optional"),
		),
		check("last", nil),
	)

	result := runSequential(
		context.Background(),
		plan,
		invokeSequenceCheck,
	)

	if result.State != StateFailed {
		t.Fatalf("unexpected run state: %s", result.State)
	}

	if !errors.Is(result.Err(), failure) {
		t.Fatal("original execution failure not preserved")
	}

	if !slices.Equal(
		observed,
		[]string{"first", "failing"},
	) {
		t.Fatalf("unexpected executed operations: %v", observed)
	}

	requireSequenceStates(t, result.Steps,
		"first:passed",
		"group:failed",
		"failing:failed",
		"unreached-group:not-run",
		"unreached-child:not-run",
		"unreached-optional:not-run",
		"last:not-run",
	)

	group := result.Steps[1]

	if !errors.Is(group.Err, failure) {
		t.Fatal("group discarded its child failure")
	}

	if !errors.Is(group.Children[0].Err, failure) {
		t.Fatal("failed step discarded its original error")
	}
}

func TestSequentialCancellation(t *testing.T) {
	t.Parallel()

	t.Run("cancelled before execution", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		calls := 0

		plan := sequencePlan(
			sequenceCheck(
				"first",
				func(context.Context) error {
					calls++
					return nil
				},
			),
			sequenceSkip("optional"),
		)

		result := runSequential(
			ctx,
			plan,
			invokeSequenceCheck,
		)

		if result.State != StateCancelled {
			t.Fatalf("unexpected cancellation state: %s", result.State)
		}

		if !errors.Is(result.Err(), context.Canceled) {
			t.Fatal("context cancellation not preserved")
		}

		if calls != 0 {
			t.Fatal("operation invoked after cancellation")
		}

		requireSequenceStates(t, result.Steps,
			"first:not-run",
			"optional:not-run",
		)
	})

	t.Run("cancelled during operation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		var observed []string

		plan := sequencePlan(
			sequenceGroup(
				"group",
				sequenceCheck(
					"first",
					func(actual context.Context) error {
						observed = append(observed, "first")
						cancel()
						return actual.Err()
					},
				),
				sequenceCheck(
					"second",
					func(context.Context) error {
						observed = append(observed, "second")
						return nil
					},
				),
			),
			sequenceSkip("optional"),
		)

		result := runSequential(
			ctx,
			plan,
			invokeSequenceCheck,
		)

		if result.State != StateCancelled {
			t.Fatalf("unexpected cancellation state: %s", result.State)
		}

		if !errors.Is(result.Err(), context.Canceled) {
			t.Fatal("cancellation identity lost")
		}

		if !slices.Equal(observed, []string{"first"}) {
			t.Fatalf("execution continued: %v", observed)
		}

		requireSequenceStates(t, result.Steps,
			"group:cancelled",
			"first:cancelled",
			"second:not-run",
			"optional:not-run",
		)
	})
}

func TestSequentialSkipped(t *testing.T) {
	t.Parallel()

	plan := sequencePlan(
		sequenceSkip("optional-first"),
		sequenceGroup(
			"group",
			sequenceSkip("optional-second"),
			sequenceSkip("optional-third"),
		),
	)

	calls := 0

	result := runSequential(
		context.Background(),
		plan,
		func(context.Context, Step) error {
			calls++
			return errors.New("unexpected invocation")
		},
	)

	if result.State != StatePassed || result.Err() != nil {
		t.Fatalf(
			"explicit skips rejected: %s, %v",
			result.State,
			result.Err(),
		)
	}

	if calls != 0 {
		t.Fatal("skipped operation was executed")
	}

	requireSequenceStates(t, result.Steps,
		"optional-first:skipped",
		"group:passed",
		"optional-second:skipped",
		"optional-third:skipped",
	)

	skipped := []StepResult{
		result.Steps[0],
		result.Steps[1].Children[0],
		result.Steps[1].Children[1],
	}

	for _, step := range skipped {
		if step.SkipReason != "Not applicable" {
			t.Fatal("declared skip reason not preserved")
		}
	}
}

func TestSequentialInvalidPlan(t *testing.T) {
	t.Parallel()

	calls := 0

	plan := sequencePlan(
		sequenceCheck(
			"duplicate",
			func(context.Context) error {
				calls++
				return nil
			},
		),
		sequenceCheck(
			"duplicate",
			func(context.Context) error {
				calls++
				return nil
			},
		),
	)

	result := runSequential(
		context.Background(),
		plan,
		invokeSequenceCheck,
	)

	if result.State != StateFailed {
		t.Fatalf("invalid plan accepted: %s", result.State)
	}

	if !errors.Is(result.Err(), ErrInvalidPlan) {
		t.Fatal("invalid plan error identity lost")
	}

	if calls != 0 {
		t.Fatal("invalid plan executed operations")
	}

	if len(result.Steps) != 0 {
		t.Fatal("invalid plan established execution results")
	}
}
