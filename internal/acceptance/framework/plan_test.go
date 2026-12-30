package framework_test

import (
	"context"
	"errors"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/framework"
)

func operation(context.Context, framework.Progress) error {
	return nil
}

func leaf(id string) framework.Step {
	return framework.Step{
		ID:        id,
		Title:     "Example operation",
		Operation: operation,
	}
}

func plan(steps ...framework.Step) framework.Plan {
	return framework.Plan{
		ID:    "example-plan",
		Title: "Example acceptance",
		Steps: steps,
	}
}

func TestPlanValid(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		plan framework.Plan
	}{
		{
			name: "single operation",
			plan: plan(leaf("first")),
		},
		{
			name: "ordered operations",
			plan: plan(leaf("first"), leaf("second")),
		},
		{
			name: "group",
			plan: plan(framework.Step{
				ID:       "group",
				Title:    "Group",
				Children: []framework.Step{leaf("child")},
			}),
		},
		{
			name: "nested group",
			plan: plan(framework.Step{
				ID:    "outer",
				Title: "Outer group",
				Children: []framework.Step{
					{
						ID:       "inner",
						Title:    "Inner group",
						Children: []framework.Step{leaf("child")},
					},
					leaf("second"),
				},
			}),
		},
		{
			name: "explicit skip",
			plan: plan(
				leaf("required"),
				framework.Step{
					ID:         "optional",
					Title:      "Optional operation",
					SkipReason: "Not applicable",
				},
			),
		},
		{
			name: "finalization",
			plan: framework.Plan{
				ID:    "with-finalizer",
				Title: "Acceptance with finalization",
				Steps: []framework.Step{leaf("first")},
				Finalize: func(context.Context) error {
					return nil
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.plan.Validate(); err != nil {
				t.Fatalf("valid plan rejected: %v", err)
			}
		})
	}
}

func TestPlanValidationDoesNotExecute(t *testing.T) {
	t.Parallel()

	var operations int
	var finalizations int

	value := plan(framework.Step{
		ID:    "operation",
		Title: "Operation",
		Operation: func(context.Context, framework.Progress) error {
			operations++
			return nil
		},
	})

	value.Finalize = func(context.Context) error {
		finalizations++
		return nil
	}

	for range 2 {
		if err := value.Validate(); err != nil {
			t.Fatalf("validation failed: %v", err)
		}
	}

	if operations != 0 {
		t.Fatalf("validation executed operations: %d", operations)
	}

	if finalizations != 0 {
		t.Fatalf("validation executed finalization: %d", finalizations)
	}
}

func TestPlanInvalid(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		plan framework.Plan
	}{
		{
			name: "empty plan",
			plan: framework.Plan{},
		},
		{
			name: "missing plan identity",
			plan: framework.Plan{
				Title: "Acceptance",
				Steps: []framework.Step{leaf("first")},
			},
		},
		{
			name: "missing plan title",
			plan: framework.Plan{
				ID:    "acceptance",
				Steps: []framework.Step{leaf("first")},
			},
		},
		{
			name: "empty steps",
			plan: plan(),
		},
		{
			name: "missing step identity",
			plan: plan(leaf("")),
		},
		{
			name: "missing step title",
			plan: plan(framework.Step{
				ID:        "first",
				Operation: operation,
			}),
		},
		{
			name: "missing operation",
			plan: plan(framework.Step{
				ID:    "first",
				Title: "First",
			}),
		},
		{
			name: "duplicate step identity",
			plan: plan(leaf("same"), leaf("same")),
		},
		{
			name: "duplicate nested identity",
			plan: plan(
				leaf("same"),
				framework.Step{
					ID:       "group",
					Title:    "Group",
					Children: []framework.Step{leaf("same")},
				},
			),
		},
		{
			name: "empty group",
			plan: plan(framework.Step{
				ID:       "group",
				Title:    "Group",
				Children: []framework.Step{},
			}),
		},
		{
			name: "operation and group",
			plan: plan(framework.Step{
				ID:        "mixed",
				Title:     "Mixed operation",
				Operation: operation,
				Children:  []framework.Step{leaf("child")},
			}),
		},
		{
			name: "skipped operation",
			plan: plan(framework.Step{
				ID:         "mixed",
				Title:      "Mixed operation",
				Operation:  operation,
				SkipReason: "Not applicable",
			}),
		},
		{
			name: "skipped group with children",
			plan: plan(framework.Step{
				ID:         "mixed",
				Title:      "Mixed group",
				Children:   []framework.Step{leaf("child")},
				SkipReason: "Not applicable",
			}),
		},
		{
			name: "blank skip reason",
			plan: plan(framework.Step{
				ID:         "optional",
				Title:      "Optional",
				SkipReason: " \t ",
			}),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.plan.Validate(); !errors.Is(err, framework.ErrInvalidPlan) {
				t.Fatalf("expected invalid plan error, got %v", err)
			}
		})
	}
}
