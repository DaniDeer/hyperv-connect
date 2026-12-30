package framework_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/framework"
)

func requireValidPlan(t *testing.T, value framework.Plan) {
	t.Helper()

	if err := value.Validate(); err != nil {
		t.Fatalf("valid boundary plan rejected: %v", err)
	}
}

func requireInvalidPlan(t *testing.T, value framework.Plan) {
	t.Helper()

	if err := value.Validate(); !errors.Is(err, framework.ErrInvalidPlan) {
		t.Fatalf("expected invalid plan error, got %v", err)
	}
}

func nestedPlan(depth int) framework.Plan {
	step := leaf("operation")

	for level := 1; level < depth; level++ {
		step = framework.Step{
			ID:       fmt.Sprintf("group-%d", level),
			Title:    "Nested group",
			Children: []framework.Step{step},
		}
	}

	return plan(step)
}

func numberedSteps(count int) []framework.Step {
	steps := make([]framework.Step, count)

	for index := range steps {
		steps[index] = leaf(fmt.Sprintf("operation-%d", index))
	}

	return steps
}

func TestPlanBoundary(t *testing.T) {
	t.Parallel()

	t.Run("identity length", func(t *testing.T) {
		requireValidPlan(t, plan(leaf(strings.Repeat("a", 64))))
		requireInvalidPlan(t, plan(leaf(strings.Repeat("a", 65))))
	})

	t.Run("valid identity syntax", func(t *testing.T) {
		requireValidPlan(t, plan(leaf("a")))
		requireValidPlan(t, plan(leaf("network-1-tcp")))
	})

	t.Run("invalid identity syntax", func(t *testing.T) {
		for _, value := range []string{
			"A",
			"1step",
			"-step",
			"step-",
			"step--one",
			"step_one",
			"step one",
			"step/one",
			"step\none",
			"prüfung",
		} {
			t.Run(fmt.Sprintf("%q", value), func(t *testing.T) {
				requireInvalidPlan(t, plan(leaf(value)))
			})
		}
	})

	t.Run("plan identity length", func(t *testing.T) {
		value := plan(leaf("operation"))

		value.ID = strings.Repeat("a", 64)
		requireValidPlan(t, value)

		value.ID = strings.Repeat("a", 65)
		requireInvalidPlan(t, value)
	})

	t.Run("title length", func(t *testing.T) {
		value := plan(leaf("operation"))

		value.Title = strings.Repeat("a", 256)
		requireValidPlan(t, value)

		value.Title = strings.Repeat("a", 257)
		requireInvalidPlan(t, value)
	})

	t.Run("step title length in bytes", func(t *testing.T) {
		step := leaf("operation")

		step.Title = strings.Repeat("ä", 128)
		requireValidPlan(t, plan(step))

		step.Title = strings.Repeat("ä", 129)
		requireInvalidPlan(t, plan(step))
	})

	t.Run("valid Unicode title", func(t *testing.T) {
		step := leaf("operation")
		step.Title = "Prüfung der Netzwerkverbindung"

		requireValidPlan(t, plan(step))
	})

	t.Run("invalid presentation text", func(t *testing.T) {
		for _, value := range []string{
			" ",
			"\n",
			"Title\nInjected line",
			"Title\x1b[31m",
			"Title\u202e",
			string([]byte{0xff}),
		} {
			t.Run(fmt.Sprintf("%q", value), func(t *testing.T) {
				step := leaf("operation")
				step.Title = value

				requireInvalidPlan(t, plan(step))
			})
		}
	})

	t.Run("skip reason length", func(t *testing.T) {
		step := framework.Step{
			ID:         "optional",
			Title:      "Optional operation",
			SkipReason: strings.Repeat("a", 512),
		}

		requireValidPlan(t, plan(step))

		step.SkipReason = strings.Repeat("a", 513)

		requireInvalidPlan(t, plan(step))
	})

	t.Run("skip with empty child sequence", func(t *testing.T) {
		requireInvalidPlan(t, plan(framework.Step{
			ID:         "skipped",
			Title:      "Skipped",
			SkipReason: "Not applicable",
			Children:   []framework.Step{},
		}))
	})

	t.Run("operation with empty child sequence", func(t *testing.T) {
		step := leaf("operation")
		step.Children = []framework.Step{}

		requireInvalidPlan(t, plan(step))
	})

	t.Run("nesting depth", func(t *testing.T) {
		requireValidPlan(t, nestedPlan(16))
		requireInvalidPlan(t, nestedPlan(17))
	})

	t.Run("total step count", func(t *testing.T) {
		requireValidPlan(t, plan(numberedSteps(1024)...))
		requireInvalidPlan(t, plan(numberedSteps(1025)...))
	})

	t.Run("group counts toward total", func(t *testing.T) {
		group := framework.Step{
			ID:       "group",
			Title:    "Group",
			Children: numberedSteps(1023),
		}

		requireValidPlan(t, plan(group))

		requireInvalidPlan(t, plan(
			group,
			leaf("additional"),
		))
	})

	t.Run("cyclic group", func(t *testing.T) {
		children := make([]framework.Step, 1)

		children[0] = framework.Step{
			ID:       "cycle",
			Title:    "Cyclic group",
			Children: children,
		}

		requireInvalidPlan(t, plan(children...))
	})

	t.Run("shared group repeated", func(t *testing.T) {
		children := []framework.Step{leaf("child")}

		requireInvalidPlan(t, plan(
			framework.Step{
				ID:       "first",
				Title:    "First group",
				Children: children,
			},
			framework.Step{
				ID:       "second",
				Title:    "Second group",
				Children: children,
			},
		))
	})

	t.Run("plan remains unchanged", func(t *testing.T) {
		children := []framework.Step{
			leaf("first"),
			leaf("second"),
		}

		value := plan(framework.Step{
			ID:       "group",
			Title:    "Group",
			Children: children,
		})

		value.Steps = append(value.Steps, leaf("third"))

		requireValidPlan(t, value)

		if value.ID != "example-plan" ||
			value.Title != "Example acceptance" ||
			len(value.Steps) != 2 ||
			value.Steps[0].ID != "group" ||
			value.Steps[1].ID != "third" ||
			len(value.Steps[0].Children) != 2 ||
			value.Steps[0].Children[0].ID != "first" ||
			value.Steps[0].Children[1].ID != "second" ||
			children[0].Operation == nil ||
			children[1].Operation == nil {
			t.Fatal("validation modified the declared plan")
		}
	})

	t.Run("independent validation state", func(t *testing.T) {
		first := plan(leaf("operation"))
		second := plan(leaf("operation"))

		requireValidPlan(t, first)
		requireValidPlan(t, second)
		requireValidPlan(t, first)
	})

	t.Run("concurrent plan validation", func(t *testing.T) {
		value := nestedPlan(8)

		for index := range 8 {
			t.Run(fmt.Sprintf("validation-%d", index), func(t *testing.T) {
				t.Parallel()
				requireValidPlan(t, value)
			})
		}
	})
}
