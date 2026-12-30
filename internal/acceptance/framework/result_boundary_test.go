package framework_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/framework"
)

type resultBoundaryError struct {
	code int
}

func (e *resultBoundaryError) Error() string {
	return fmt.Sprintf("boundary error %d", e.code)
}

func TestResultBoundary(t *testing.T) {
	t.Parallel()

	t.Run("unknown identities", func(t *testing.T) {
		for _, invalid := range []framework.State{
			"",
			" ",
			"PENDING",
			"running ",
			"not_run",
			"not run",
			"waiting\n",
			"unknown",
		} {
			if invalid.Valid() {
				t.Errorf("unknown state recognized: %q", invalid)
			}

			if invalid.Terminal() {
				t.Errorf("unknown state classified as terminal: %q", invalid)
			}

			if invalid.CanTransitionTo(invalid) {
				t.Errorf("unknown state transition accepted: %q", invalid)
			}
		}
	})

	t.Run("terminal states remain terminal", func(t *testing.T) {
		terminal := []framework.State{
			framework.StatePassed,
			framework.StateFailed,
			framework.StateCancelled,
			framework.StateSkipped,
			framework.StateNotRun,
		}

		targets := []framework.State{
			framework.StatePending,
			framework.StateRunning,
			framework.StateWaiting,
			framework.StatePassed,
			framework.StateFailed,
			framework.StateCancelled,
			framework.StateSkipped,
			framework.StateNotRun,
			"",
			"invalid",
		}

		for _, from := range terminal {
			for _, to := range targets {
				if from.CanTransitionTo(to) {
					t.Errorf(
						"terminal state transition accepted: %s to %s",
						from,
						to,
					)
				}
			}
		}
	})

	t.Run("waiting requires explicit resumption", func(t *testing.T) {
		if framework.StateWaiting.CanTransitionTo(framework.StatePassed) {
			t.Fatal("waiting accepted as successful completion")
		}

		if !framework.StateWaiting.CanTransitionTo(framework.StateRunning) {
			t.Fatal("waiting cannot resume")
		}

		if !framework.StateRunning.CanTransitionTo(framework.StatePassed) {
			t.Fatal("resumed operation cannot complete")
		}
	})

	t.Run("failed operation cannot be skipped", func(t *testing.T) {
		if framework.StateFailed.CanTransitionTo(framework.StateSkipped) {
			t.Fatal("failure reclassified as skipped")
		}

		if framework.StateCancelled.CanTransitionTo(framework.StatePassed) {
			t.Fatal("cancellation reclassified as success")
		}
	})

	t.Run("all error combinations", func(t *testing.T) {
		causes := []error{
			errors.New("execution"),
			errors.New("reporting"),
			errors.New("finalization"),
		}

		for mask := range 8 {
			t.Run(fmt.Sprintf("mask-%d", mask), func(t *testing.T) {
				result := framework.RunResult{}

				if mask&1 != 0 {
					result.ExecutionError = causes[0]
				}

				if mask&2 != 0 {
					result.ReporterError = causes[1]
				}

				if mask&4 != 0 {
					result.FinalizationError = causes[2]
				}

				combined := result.Err()

				if mask == 0 {
					if combined != nil {
						t.Fatal("empty result generated an error")
					}

					return
				}

				if combined == nil {
					t.Fatal("nonempty error combination discarded")
				}

				for index, cause := range causes {
					expected := mask&(1<<index) != 0

					if errors.Is(combined, cause) != expected {
						t.Errorf(
							"unexpected error membership at index %d",
							index,
						)
					}
				}
			})
		}
	})

	t.Run("original typed error preserved", func(t *testing.T) {
		cause := &resultBoundaryError{code: 42}

		result := framework.RunResult{
			ExecutionError: fmt.Errorf("operation: %w", cause),
			ReporterError:  errors.New("reporting failure"),
		}

		combined := result.Err()

		var recovered *resultBoundaryError

		if !errors.As(combined, &recovered) {
			t.Fatal("original typed error not preserved")
		}

		if recovered != cause || recovered.code != 42 {
			t.Fatal("original typed error identity changed")
		}
	})

	t.Run("context cancellation preserved", func(t *testing.T) {
		reporterFailure := errors.New("reporter failure")

		result := framework.RunResult{
			State:          framework.StateCancelled,
			ExecutionError: context.Canceled,
			ReporterError:  reporterFailure,
		}

		combined := result.Err()

		if !errors.Is(combined, context.Canceled) {
			t.Fatal("context cancellation identity lost")
		}

		if !errors.Is(combined, reporterFailure) {
			t.Fatal("reporting error identity lost")
		}

		if result.State != framework.StateCancelled {
			t.Fatal("error aggregation modified the result state")
		}
	})

	t.Run("deadline failure preserved", func(t *testing.T) {
		result := framework.RunResult{
			State: framework.StateFailed,
			ExecutionError: fmt.Errorf(
				"deadline: %w",
				context.DeadlineExceeded,
			),
			FinalizationError: errors.New("cleanup failed"),
		}

		combined := result.Err()

		if !errors.Is(combined, context.DeadlineExceeded) {
			t.Fatal("deadline identity lost")
		}

		if !errors.Is(combined, result.FinalizationError) {
			t.Fatal("finalization failure lost")
		}
	})

	t.Run("nested joined errors", func(t *testing.T) {
		first := errors.New("first failure")
		second := errors.New("second failure")
		cleanup := errors.New("cleanup failure")

		result := framework.RunResult{
			ExecutionError:    errors.Join(first, second),
			FinalizationError: cleanup,
		}

		combined := result.Err()

		for _, expected := range []error{first, second, cleanup} {
			if !errors.Is(combined, expected) {
				t.Errorf("nested error identity lost: %v", expected)
			}
		}
	})

	t.Run("successful finalization preserves failure", func(t *testing.T) {
		failure := errors.New("operation failed")

		result := framework.RunResult{
			State:          framework.StateFailed,
			ExecutionError: failure,
		}

		if !errors.Is(result.Err(), failure) {
			t.Fatal("operation failure erased")
		}

		if result.State != framework.StateFailed {
			t.Fatal("failed result changed")
		}
	})

	t.Run("result snapshots remain unchanged", func(t *testing.T) {
		failure := errors.New("operation failed")

		result := framework.RunResult{
			PlanID:         "example",
			State:          framework.StateFailed,
			Elapsed:        2 * time.Second,
			ExecutionError: failure,
			Steps: []framework.StepResult{
				{
					ID:      "group",
					State:   framework.StateFailed,
					Elapsed: 2 * time.Second,
					Children: []framework.StepResult{
						{
							ID:    "first",
							State: framework.StateFailed,
							Err:   failure,
						},
						{
							ID:    "second",
							State: framework.StateNotRun,
						},
					},
				},
			},
		}

		for range 3 {
			if !errors.Is(result.Err(), failure) {
				t.Fatal("repeated error acquisition changed outcome")
			}
		}

		if result.PlanID != "example" ||
			result.State != framework.StateFailed ||
			result.Elapsed != 2*time.Second ||
			result.ExecutionError != failure || //nolint:errorlint // Verify exact snapshot error identity.
			len(result.Steps) != 1 ||
			len(result.Steps[0].Children) != 2 ||
			result.Steps[0].Children[0].Err != failure || //nolint:errorlint // Verify exact child error identity.
			result.Steps[0].Children[1].State != framework.StateNotRun {
			t.Fatal("result aggregation modified the snapshot")
		}
	})

	t.Run("concurrent error acquisition", func(t *testing.T) {
		failure := errors.New("shared immutable error")

		result := framework.RunResult{
			State:          framework.StateFailed,
			ExecutionError: failure,
		}

		for index := range 8 {
			t.Run(fmt.Sprintf("reader-%d", index), func(t *testing.T) {
				t.Parallel()

				if !errors.Is(result.Err(), failure) {
					t.Fatal("concurrent error acquisition lost identity")
				}

				if !result.State.Terminal() {
					t.Fatal("concurrent state classification failed")
				}
			})
		}
	})
}
