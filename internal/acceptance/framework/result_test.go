package framework_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/framework"
)

func TestStateContract(t *testing.T) {
	t.Parallel()

	cases := []struct {
		state    framework.State
		identity string
		terminal bool
	}{
		{framework.StatePending, "pending", false},
		{framework.StateRunning, "running", false},
		{framework.StateWaiting, "waiting", false},
		{framework.StatePassed, "passed", true},
		{framework.StateFailed, "failed", true},
		{framework.StateCancelled, "cancelled", true},
		{framework.StateSkipped, "skipped", true},
		{framework.StateNotRun, "not-run", true},
	}

	for _, tc := range cases {
		t.Run(tc.identity, func(t *testing.T) {
			if string(tc.state) != tc.identity {
				t.Errorf("unexpected state identity: %q", tc.state)
			}

			if !tc.state.Valid() {
				t.Error("declared state is not recognized")
			}

			if tc.state.Terminal() != tc.terminal {
				t.Errorf("unexpected terminal classification")
			}
		})
	}
}

func TestStateTransitions(t *testing.T) {
	t.Parallel()

	type state = framework.State

	allowed := map[state][]state{
		framework.StatePending: {
			framework.StateRunning,
			framework.StateSkipped,
			framework.StateNotRun,
		},
		framework.StateRunning: {
			framework.StateWaiting,
			framework.StatePassed,
			framework.StateFailed,
			framework.StateCancelled,
		},
		framework.StateWaiting: {
			framework.StateRunning,
			framework.StateFailed,
			framework.StateCancelled,
		},
	}

	states := []state{
		framework.StatePending,
		framework.StateRunning,
		framework.StateWaiting,
		framework.StatePassed,
		framework.StateFailed,
		framework.StateCancelled,
		framework.StateSkipped,
		framework.StateNotRun,
	}

	for _, from := range states {
		for _, to := range states {
			t.Run(fmt.Sprintf("%s-to-%s", from, to), func(t *testing.T) {
				expected := false

				for _, target := range allowed[from] {
					if target == to {
						expected = true
						break
					}
				}

				if actual := from.CanTransitionTo(to); actual != expected {
					t.Errorf(
						"transition %s to %s: got %t, want %t",
						from,
						to,
						actual,
						expected,
					)
				}
			})
		}
	}
}

func TestRunResultErrors(t *testing.T) {
	t.Parallel()

	executionError := errors.New("operation failed")
	reporterError := errors.New("reporter failed")
	finalizationError := errors.New("finalization failed")

	cases := []struct {
		name   string
		result framework.RunResult
		errors []error
	}{
		{
			name: "execution failure",
			result: framework.RunResult{
				State:          framework.StateFailed,
				ExecutionError: executionError,
			},
			errors: []error{executionError},
		},
		{
			name: "reporter failure",
			result: framework.RunResult{
				State:         framework.StateFailed,
				ReporterError: reporterError,
			},
			errors: []error{reporterError},
		},
		{
			name: "finalization failure",
			result: framework.RunResult{
				State:             framework.StateFailed,
				FinalizationError: finalizationError,
			},
			errors: []error{finalizationError},
		},
		{
			name: "combined failures",
			result: framework.RunResult{
				State:             framework.StateFailed,
				ExecutionError:    executionError,
				ReporterError:     reporterError,
				FinalizationError: finalizationError,
			},
			errors: []error{
				executionError,
				reporterError,
				finalizationError,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			actual := tc.result.Err()

			if actual == nil {
				t.Fatal("result discarded failure")
			}

			for _, expected := range tc.errors {
				if !errors.Is(actual, expected) {
					t.Errorf("original error not preserved: %v", expected)
				}
			}
		})
	}
}

func TestResultControls(t *testing.T) {
	t.Parallel()

	invalid := []framework.State{
		"",
		"unknown",
		"Passed",
		"not_run",
	}

	for _, state := range invalid {
		t.Run(fmt.Sprintf("%q", state), func(t *testing.T) {
			if state.Valid() || state.Terminal() {
				t.Fatalf("invalid state accepted: %q", state)
			}

			if state.CanTransitionTo(framework.StateRunning) {
				t.Fatal("invalid source state accepted")
			}

			if framework.StateRunning.CanTransitionTo(state) {
				t.Fatal("invalid target state accepted")
			}
		})
	}

	result := framework.RunResult{
		PlanID:  "example",
		State:   framework.StatePassed,
		Elapsed: time.Second,
		Steps: []framework.StepResult{
			{
				ID:      "required",
				State:   framework.StatePassed,
				Elapsed: time.Second,
			},
			{
				ID:         "optional",
				State:      framework.StateSkipped,
				SkipReason: "Not applicable",
			},
		},
	}

	if err := result.Err(); err != nil {
		t.Fatalf("successful result reported failure: %v", err)
	}
}
