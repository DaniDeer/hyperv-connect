package framework

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

type reporterContextKey struct{}

func TestReporterPublicDelivery(t *testing.T) {
	t.Parallel()

	ctx := context.WithValue(
		t.Context(),
		reporterContextKey{},
		"scenario-value",
	)

	var events []Event
	var contexts []context.Context

	plan := sequencePlan(
		Step{
			ID:    "check",
			Title: "Observed operation",
			Operation: func(
				_ context.Context,
				progress Progress,
			) error {
				if err := progress.Wait(WaitObservation{
					Message: "Waiting",
				}); err != nil {
					return err
				}

				return progress.Resume()
			},
		},
	)

	plan.Finalize = func(context.Context) error {
		return nil
	}

	result := Run(
		ctx,
		plan,
		Config{
			FinalizationBudget: time.Minute,
			ReportingBudget:    time.Minute,
			Reporter: func(
				reportContext context.Context,
				event Event,
			) error {
				events = append(events, event)
				contexts = append(contexts, reportContext)

				if reportContext.Value(reporterContextKey{}) !=
					"scenario-value" {
					t.Error("reporter context value lost")
				}

				if _, exists := reportContext.Deadline(); !exists {
					t.Error("reporting deadline missing")
				}

				return reportContext.Err()
			},
		},
	)

	if result.State != StatePassed || result.Err() != nil {
		t.Fatalf("observed public execution failed: %v", result.Err())
	}

	expected := []EventKind{
		EventRunStarted,
		EventStepStarted,
		EventStepWaiting,
		EventStepResumed,
		EventStepCompleted,
		EventFinalizationStarted,
		EventFinalizationCompleted,
		EventRunCompleted,
	}

	actual := make([]EventKind, 0, len(events))

	for index, event := range events {
		actual = append(actual, event.Kind)

		if err := event.Validate(); err != nil {
			t.Fatal(err)
		}

		if event.PlanID != plan.ID ||
			event.ExecutionID != events[0].ExecutionID ||
			event.Sequence != uint64(index+1) {
			t.Fatal("invalid public event identity")
		}
	}

	if !slices.Equal(actual, expected) {
		t.Fatalf(
			"public event sequence: got %v, want %v",
			actual,
			expected,
		)
	}

	for _, reportContext := range contexts {
		if !errors.Is(reportContext.Err(), context.Canceled) {
			t.Error("reporting context was not released")
		}
	}
}

func TestReporterConfiguration(t *testing.T) {
	t.Parallel()

	reporter := func(context.Context, Event) error {
		t.Error("invalid configuration invoked reporter")

		return nil
	}

	tests := []struct {
		name   string
		config Config
	}{
		{
			name: "missing reporting budget",
			config: Config{
				Reporter: reporter,
			},
		},
		{
			name: "negative reporting budget",
			config: Config{
				Reporter:        reporter,
				ReportingBudget: -time.Second,
			},
		},
		{
			name: "budget without reporter",
			config: Config{
				ReportingBudget: time.Second,
			},
		},
		{
			name: "negative budget without reporter",
			config: Config{
				ReportingBudget: -time.Second,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			clock := newDeterministicExecutionClock()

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

			result := runWithClock(
				t.Context(),
				plan,
				test.config,
				clock,
			)

			if result.State != StateFailed ||
				!errors.Is(result.ExecutionError, ErrInvalidConfig) {
				t.Fatal("invalid reporter configuration accepted")
			}

			if calls != 0 ||
				clock.reads != 0 ||
				result.Elapsed != 0 ||
				result.ReporterError != nil {
				t.Fatal("invalid configuration entered execution")
			}
		})
	}
}

func TestReporterFailureIsolation(t *testing.T) {
	t.Parallel()

	reportFailure := errors.New("original reporter failure")
	laterFailure := errors.New("later reporter failure")
	technicalFailure := errors.New("original technical failure")
	cleanupFailure := errors.New("original finalization failure")

	var events []EventKind

	calls := 0
	finalizations := 0

	plan := sequencePlan(
		sequenceCheck(
			"check",
			func(context.Context) error {
				calls++

				return technicalFailure
			},
		),
	)

	plan.Finalize = func(context.Context) error {
		finalizations++

		return cleanupFailure
	}

	result := Run(
		t.Context(),
		plan,
		Config{
			FinalizationBudget: time.Minute,
			ReportingBudget:    time.Minute,
			Reporter: func(
				_ context.Context,
				event Event,
			) error {
				events = append(events, event.Kind)

				switch event.Kind {
				case EventRunStarted:
					return reportFailure

				case EventStepCompleted:
					return laterFailure

				default:
					return nil
				}
			},
		},
	)

	if result.State != StateFailed ||
		!errors.Is(result.ReporterError, reportFailure) ||
		errors.Is(result.ReporterError, laterFailure) {
		t.Fatal("first reporter failure was not preserved")
	}

	if !errors.Is(result.ExecutionError, technicalFailure) ||
		!errors.Is(result.FinalizationError, cleanupFailure) ||
		calls != 1 ||
		finalizations != 1 {
		t.Fatal("reporting failure modified technical execution")
	}

	expected := []EventKind{
		EventRunStarted,
		EventStepStarted,
		EventStepCompleted,
		EventFinalizationStarted,
		EventFinalizationCompleted,
		EventRunCompleted,
	}

	if !slices.Equal(events, expected) {
		t.Fatal("reporting failure interrupted lifecycle publication")
	}
}

func TestReporterCancellation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var events []Event

	finalizations := 0

	plan := sequencePlan(
		sequenceCheck(
			"cancelled",
			func(context.Context) error {
				cancel()

				return nil
			},
		),
		sequenceSkip("unreached"),
	)

	plan.Finalize = func(cleanup context.Context) error {
		finalizations++

		return cleanup.Err()
	}

	result := Run(
		ctx,
		plan,
		Config{
			FinalizationBudget: time.Minute,
			ReportingBudget:    time.Minute,
			Reporter: func(
				reportContext context.Context,
				event Event,
			) error {
				events = append(events, event)

				return reportContext.Err()
			},
		},
	)

	if result.State != StateCancelled ||
		!errors.Is(result.ExecutionError, context.Canceled) ||
		result.ReporterError != nil ||
		result.FinalizationError != nil ||
		finalizations != 1 {
		t.Fatalf("cancelled reporting lifecycle failed: %v", result.Err())
	}

	expected := []EventKind{
		EventRunStarted,
		EventStepStarted,
		EventStepCompleted,
		EventStepCompleted,
		EventFinalizationStarted,
		EventFinalizationCompleted,
		EventRunCompleted,
	}

	actual := make([]EventKind, 0, len(events))

	for _, event := range events {
		actual = append(actual, event.Kind)
	}

	if !slices.Equal(actual, expected) {
		t.Fatalf("incomplete cancelled lifecycle: %v", actual)
	}
}

func TestReporterCallbackLocks(t *testing.T) {
	t.Parallel()

	var retained *operationProgress

	waitEvents := 0
	resumeEvents := 0

	plan := sequencePlan(
		Step{
			ID:    "progress",
			Title: "Progress observation",
			Operation: func(
				_ context.Context,
				progress Progress,
			) error {
				var valid bool

				retained, valid = progress.(*operationProgress)
				if !valid {
					return errors.New("invalid progress capability")
				}

				if err := progress.Wait(WaitObservation{
					Message: "Waiting",
				}); err != nil {
					return err
				}

				return progress.Resume()
			},
		},
	)

	result := Run(
		t.Context(),
		plan,
		Config{
			ReportingBudget: time.Minute,
			Reporter: func(
				_ context.Context,
				event Event,
			) error {
				switch event.Kind {
				case EventStepWaiting:
					waitEvents++

				case EventStepResumed:
					resumeEvents++

				default:
					return nil
				}

				if retained == nil {
					return errors.New("progress capability missing")
				}

				if !retained.mu.TryLock() {
					return errors.New("progress state mutex held")
				}
				retained.mu.Unlock()

				if !retained.delivery.TryLock() {
					return errors.New("progress delivery mutex held")
				}
				retained.delivery.Unlock()

				return nil
			},
		},
	)

	if result.State != StatePassed ||
		result.Err() != nil ||
		waitEvents != 1 ||
		resumeEvents != 1 {
		t.Fatalf("invalid reporter callback boundary: %v", result.Err())
	}
}

func TestReporterControls(t *testing.T) {
	t.Parallel()

	t.Run("unobserved execution", func(t *testing.T) {
		calls := 0

		result := Run(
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
			Config{},
		)

		if result.State != StatePassed ||
			result.Err() != nil ||
			calls != 1 {
			t.Fatal("default public execution contract changed")
		}
	})

	t.Run("invalid plan", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		calls := 0

		result := runWithClock(
			t.Context(),
			Plan{},
			Config{
				ReportingBudget: time.Minute,
				Reporter: func(context.Context, Event) error {
					calls++

					return nil
				},
			},
			clock,
		)

		if !errors.Is(result.ExecutionError, ErrInvalidPlan) ||
			calls != 0 ||
			clock.reads != 0 {
			t.Fatal("invalid plan entered reporter lifecycle")
		}
	})
}
