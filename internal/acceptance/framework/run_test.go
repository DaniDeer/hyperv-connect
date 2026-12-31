package framework_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/framework"
)

func publicRunPlan(check func(context.Context) error) framework.Plan {
	return framework.Plan{
		ID:    "public-run",
		Title: "Public acceptance run",
		Steps: []framework.Step{
			{
				ID:        "operation",
				Title:     "Technical operation",
				Operation: framework.Check(check),
			},
		},
	}
}

func TestRunInvalidFinalizationConfig(t *testing.T) {
	t.Parallel()

	executed := 0
	finalized := 0

	plan := publicRunPlan(
		func(context.Context) error {
			executed++
			return nil
		},
	)

	plan.Finalize = func(context.Context) error {
		finalized++
		return nil
	}

	result := framework.Run(
		t.Context(),
		plan,
		framework.Config{},
	)

	if result.State != framework.StateFailed ||
		!errors.Is(result.ExecutionError, framework.ErrInvalidConfig) {
		t.Errorf("invalid configuration identity lost: %v", result.Err())
	}

	if executed != 0 || finalized != 0 {
		t.Error("invalid configuration initiated execution")
	}

	if result.Elapsed != 0 || len(result.Steps) != 0 {
		t.Error("invalid configuration produced execution results")
	}

	if result.FinalizationError != nil {
		t.Error("configuration failure misclassified as cleanup failure")
	}
}

func TestRunNegativeBudget(t *testing.T) {
	t.Parallel()

	calls := 0

	plan := publicRunPlan(
		func(context.Context) error {
			calls++
			return nil
		},
	)

	result := framework.Run(
		t.Context(),
		plan,
		framework.Config{
			FinalizationBudget: -time.Second,
		},
	)

	if result.State != framework.StateFailed ||
		!errors.Is(result.Err(), framework.ErrInvalidConfig) {
		t.Error("negative configuration budget accepted")
	}

	if calls != 0 {
		t.Error("invalid configuration invoked technical operation")
	}

	if result.Elapsed != 0 || len(result.Steps) != 0 {
		t.Error("invalid configuration produced timed execution")
	}
}

func TestRunPublicControls(t *testing.T) {
	t.Parallel()

	t.Run("framework independent check", func(t *testing.T) {
		calls := 0

		plan := publicRunPlan(
			func(context.Context) error {
				calls++
				return nil
			},
		)

		result := framework.Run(
			t.Context(),
			plan,
			framework.Config{},
		)

		if result.State != framework.StatePassed ||
			result.Err() != nil ||
			calls != 1 {
			t.Fatalf("public execution failed: %v", result.Err())
		}

		if result.PlanID != plan.ID {
			t.Error("plan identity not preserved")
		}

		if len(result.Steps) != 1 ||
			result.Steps[0].State != framework.StatePassed {
			t.Fatal("public step result missing")
		}

		if result.Elapsed < 0 ||
			result.Steps[0].Elapsed < 0 {
			t.Error("negative execution duration")
		}
	})

	t.Run("declarative progress and finalization", func(t *testing.T) {
		var observed []string

		plan := publicRunPlan(
			func(context.Context) error {
				observed = append(observed, "operation")
				return nil
			},
		)

		plan.Steps = append(
			plan.Steps,
			framework.Step{
				ID:    "waiting",
				Title: "Observed waiting operation",
				Operation: func(
					_ context.Context,
					progress framework.Progress,
				) error {
					observed = append(observed, "waiting")

					if err := progress.Wait(
						framework.WaitObservation{
							Message: "Waiting for dependency",
						},
					); err != nil {
						return err
					}

					observed = append(observed, "resumed")

					return progress.Resume()
				},
			},
			framework.Step{
				ID:         "optional",
				Title:      "Optional operation",
				SkipReason: "Not applicable",
			},
		)

		plan.Finalize = func(context.Context) error {
			observed = append(observed, "finalize")
			return nil
		}

		result := framework.Run(
			t.Context(),
			plan,
			framework.Config{
				FinalizationBudget: time.Minute,
			},
		)

		if result.State != framework.StatePassed ||
			result.Err() != nil {
			t.Fatalf("declarative execution failed: %v", result.Err())
		}

		if !slices.Equal(
			observed,
			[]string{"operation", "waiting", "resumed", "finalize"},
		) {
			t.Fatalf("unexpected execution order: %v", observed)
		}

		if len(result.Steps) != 3 ||
			result.Steps[0].State != framework.StatePassed ||
			result.Steps[1].State != framework.StatePassed ||
			result.Steps[2].State != framework.StateSkipped {
			t.Fatal("unexpected public execution results")
		}
	})

	t.Run("execution and finalization errors", func(t *testing.T) {
		executionFailure := errors.New("original execution failure")
		cleanupFailure := errors.New("original cleanup failure")

		plan := publicRunPlan(
			func(context.Context) error {
				return executionFailure
			},
		)

		plan.Finalize = func(context.Context) error {
			return cleanupFailure
		}

		result := framework.Run(
			t.Context(),
			plan,
			framework.Config{
				FinalizationBudget: time.Minute,
			},
		)

		if result.State != framework.StateFailed {
			t.Fatal("combined failures reported as success")
		}

		if !errors.Is(result.ExecutionError, executionFailure) ||
			!errors.Is(result.FinalizationError, cleanupFailure) ||
			!errors.Is(result.Err(), executionFailure) ||
			!errors.Is(result.Err(), cleanupFailure) {
			t.Fatal("original error identities lost")
		}
	})

	t.Run("invalid plan does not initiate execution", func(t *testing.T) {
		plan := framework.Plan{
			Finalize: func(context.Context) error {
				t.Error("invalid plan invoked finalizer")
				return nil
			},
		}

		result := framework.Run(
			t.Context(),
			plan,
			framework.Config{
				FinalizationBudget: time.Minute,
			},
		)

		if result.State != framework.StateFailed ||
			!errors.Is(result.Err(), framework.ErrInvalidPlan) {
			t.Fatal("invalid plan accepted")
		}

		if result.Elapsed != 0 || len(result.Steps) != 0 {
			t.Fatal("invalid plan initiated execution")
		}
	})
}
