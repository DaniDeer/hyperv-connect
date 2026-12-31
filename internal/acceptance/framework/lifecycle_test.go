package framework

import (
	"context"
	"errors"
	"testing"
	"time"
)

type lifecycleExpectation struct {
	kind    EventKind
	step    string
	parent  string
	state   State
	elapsed time.Duration
	failure FailureClass
}

func requireLifecycleEvents(
	t *testing.T,
	plan Plan,
	events []Event,
	expected ...lifecycleExpectation,
) {
	t.Helper()

	if len(events) != len(expected) {
		t.Fatalf(
			"event count: got %d, want %d",
			len(events),
			len(expected),
		)
	}

	for index, event := range events {
		if err := event.Validate(); err != nil {
			t.Fatalf("invalid event %d: %v", index+1, err)
		}

		if event.ExecutionID != events[0].ExecutionID ||
			event.PlanID != plan.ID ||
			event.Sequence != uint64(index+1) {
			t.Fatalf(
				"invalid event correlation at sequence %d",
				index+1,
			)
		}

		actual := lifecycleExpectation{
			kind:    event.Kind,
			step:    event.StepID,
			parent:  event.ParentStepID,
			state:   event.State,
			elapsed: event.Elapsed,
			failure: event.Failure,
		}

		if actual != expected[index] {
			t.Errorf(
				"event %d:\ngot  %+v\nwant %+v",
				index+1,
				actual,
				expected[index],
			)
		}
	}
}

func TestLifecycleSuccess(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()
	initial := clock.current

	var events []Event

	observation := WaitObservation{
		Message:  "Waiting for dependency",
		Deadline: initial.Add(time.Minute),
	}

	plan := sequencePlan(
		sequenceGroup(
			"group",
			Step{
				ID:    "wait",
				Title: "Wait for dependency",
				Operation: func(
					_ context.Context,
					progress Progress,
				) error {
					clock.advance(time.Second)

					if err := progress.Wait(observation); err != nil {
						return err
					}

					clock.advance(2 * time.Second)

					return progress.Resume()
				},
			},
			sequenceSkip("optional"),
		),
	)

	plan.Finalize = func(context.Context) error {
		clock.advance(4 * time.Second)

		return nil
	}

	result := runWithEventSink(
		t.Context(),
		plan,
		Config{FinalizationBudget: time.Minute},
		clock,
		func(event Event) error {
			events = append(events, event)

			return nil
		},
	)

	if result.State != StatePassed || result.Err() != nil {
		t.Fatalf("valid execution failed: %v", result.Err())
	}

	requireExecutionDuration(t, "run", result.Elapsed, 7*time.Second)

	requireLifecycleEvents(t, plan, events,
		lifecycleExpectation{
			kind: EventRunStarted, state: StateRunning,
		},
		lifecycleExpectation{
			kind: EventStepStarted, step: "group",
			state: StateRunning,
		},
		lifecycleExpectation{
			kind: EventStepStarted, step: "wait",
			parent: "group", state: StateRunning,
		},
		lifecycleExpectation{
			kind: EventStepWaiting, step: "wait",
			parent: "group", state: StateWaiting,
			elapsed: time.Second,
		},
		lifecycleExpectation{
			kind: EventStepResumed, step: "wait",
			parent: "group", state: StateRunning,
			elapsed: 3 * time.Second,
		},
		lifecycleExpectation{
			kind: EventStepCompleted, step: "wait",
			parent: "group", state: StatePassed,
			elapsed: 3 * time.Second,
		},
		lifecycleExpectation{
			kind: EventStepCompleted, step: "optional",
			parent: "group", state: StateSkipped,
		},
		lifecycleExpectation{
			kind: EventStepCompleted, step: "group",
			state: StatePassed, elapsed: 3 * time.Second,
		},
		lifecycleExpectation{
			kind: EventFinalizationStarted, state: StateRunning,
		},
		lifecycleExpectation{
			kind:  EventFinalizationCompleted,
			state: StatePassed, elapsed: 4 * time.Second,
		},
		lifecycleExpectation{
			kind: EventRunCompleted, state: StatePassed,
			elapsed: 7 * time.Second,
		},
	)

	if events[3].Observation != observation {
		t.Error("wait observation was not preserved")
	}

	if events[6].SkipReason != "Not applicable" {
		t.Error("declared skip reason was not preserved")
	}

	if events[2].Title != "Wait for dependency" {
		t.Error("declared operation title was not preserved")
	}

	if !events[0].Timestamp.Equal(initial) ||
		!events[3].Timestamp.Equal(initial.Add(time.Second)) ||
		!events[10].Timestamp.Equal(initial.Add(7*time.Second)) {
		t.Error("execution event timestamps were not preserved")
	}
}

func TestLifecycleFailure(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	failure := errors.New("technical failure")
	cleanupFailure := errors.New("cleanup failure")

	var events []Event

	plan := sequencePlan(
		sequenceGroup(
			"group",
			sequenceCheck(
				"failed",
				func(context.Context) error {
					clock.advance(2 * time.Second)

					return failure
				},
			),
			sequenceGroup(
				"unreached",
				sequenceCheck(
					"child",
					func(context.Context) error {
						t.Error("unreached operation executed")

						return nil
					},
				),
			),
		),
		sequenceSkip("optional"),
	)

	plan.Finalize = func(context.Context) error {
		clock.advance(time.Second)

		return cleanupFailure
	}

	result := runWithEventSink(
		t.Context(),
		plan,
		Config{FinalizationBudget: time.Minute},
		clock,
		func(event Event) error {
			events = append(events, event)

			return nil
		},
	)

	if result.State != StateFailed ||
		!errors.Is(result.ExecutionError, failure) ||
		!errors.Is(result.FinalizationError, cleanupFailure) {
		t.Fatalf("original failure identities lost: %v", result.Err())
	}

	requireLifecycleEvents(t, plan, events,
		lifecycleExpectation{
			kind: EventRunStarted, state: StateRunning,
		},
		lifecycleExpectation{
			kind: EventStepStarted, step: "group",
			state: StateRunning,
		},
		lifecycleExpectation{
			kind: EventStepStarted, step: "failed",
			parent: "group", state: StateRunning,
		},
		lifecycleExpectation{
			kind: EventStepCompleted, step: "failed",
			parent: "group", state: StateFailed,
			elapsed: 2 * time.Second,
			failure: FailureTechnical,
		},
		lifecycleExpectation{
			kind: EventStepCompleted, step: "unreached",
			parent: "group", state: StateNotRun,
		},
		lifecycleExpectation{
			kind: EventStepCompleted, step: "child",
			parent: "unreached", state: StateNotRun,
		},
		lifecycleExpectation{
			kind: EventStepCompleted, step: "group",
			state: StateFailed, elapsed: 2 * time.Second,
			failure: FailureTechnical,
		},
		lifecycleExpectation{
			kind: EventStepCompleted, step: "optional",
			state: StateNotRun,
		},
		lifecycleExpectation{
			kind:  EventFinalizationStarted,
			state: StateRunning,
		},
		lifecycleExpectation{
			kind:  EventFinalizationCompleted,
			state: StateFailed, elapsed: time.Second,
			failure: FailureFinalization,
		},
		lifecycleExpectation{
			kind: EventRunCompleted, state: StateFailed,
			elapsed: 3 * time.Second,
			failure: FailureFinalization,
		},
	)
}

func TestLifecycleCancellation(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var events []Event

	plan := sequencePlan(
		Step{
			ID:    "wait",
			Title: "Wait for dependency",
			Operation: func(
				_ context.Context,
				progress Progress,
			) error {
				if err := progress.Wait(WaitObservation{
					Message: "Waiting",
				}); err != nil {
					return err
				}

				clock.advance(5 * time.Second)

				cancel()

				return nil
			},
		},
		sequenceSkip("unreached"),
	)

	result := runWithEventSink(
		ctx,
		plan,
		Config{},
		clock,
		func(event Event) error {
			events = append(events, event)

			return nil
		},
	)

	if result.State != StateCancelled ||
		!errors.Is(result.ExecutionError, context.Canceled) ||
		errors.Is(result.ExecutionError, ErrInvalidProgress) {
		t.Fatalf("cancellation contract changed: %v", result.Err())
	}

	requireLifecycleEvents(t, plan, events,
		lifecycleExpectation{
			kind: EventRunStarted, state: StateRunning,
		},
		lifecycleExpectation{
			kind: EventStepStarted, step: "wait",
			state: StateRunning,
		},
		lifecycleExpectation{
			kind: EventStepWaiting, step: "wait",
			state: StateWaiting,
		},
		lifecycleExpectation{
			kind: EventStepCompleted, step: "wait",
			state: StateCancelled, elapsed: 5 * time.Second,
			failure: FailureCancellation,
		},
		lifecycleExpectation{
			kind: EventStepCompleted, step: "unreached",
			state: StateNotRun,
		},
		lifecycleExpectation{
			kind: EventRunCompleted, state: StateCancelled,
			elapsed: 5 * time.Second,
			failure: FailureCancellation,
		},
	)
}

func TestLifecyclePublicationFailure(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	firstFailure := errors.New("first publication failure")
	secondFailure := errors.New("second publication failure")

	var events []Event

	calls := 0
	finalizations := 0

	plan := sequencePlan(
		sequenceCheck(
			"check",
			func(context.Context) error {
				calls++

				return nil
			},
		),
	)

	plan.Finalize = func(context.Context) error {
		finalizations++

		return nil
	}

	result := runWithEventSink(
		t.Context(),
		plan,
		Config{FinalizationBudget: time.Minute},
		clock,
		func(event Event) error {
			events = append(events, event)

			switch event.Kind {
			case EventStepStarted:
				return firstFailure
			case EventStepCompleted:
				return secondFailure
			default:
				return nil
			}
		},
	)

	if result.State != StateFailed ||
		!errors.Is(result.ReporterError, firstFailure) ||
		errors.Is(result.ReporterError, secondFailure) {
		t.Fatalf("first publication failure not retained: %v", result.Err())
	}

	if result.ExecutionError != nil ||
		result.FinalizationError != nil ||
		calls != 1 ||
		finalizations != 1 {
		t.Fatal("publication failure changed scenario execution")
	}

	requireSequenceStates(t, result.Steps, "check:passed")

	requireLifecycleEvents(t, plan, events,
		lifecycleExpectation{
			kind: EventRunStarted, state: StateRunning,
		},
		lifecycleExpectation{
			kind: EventStepStarted, step: "check",
			state: StateRunning,
		},
		lifecycleExpectation{
			kind: EventStepCompleted, step: "check",
			state: StatePassed,
		},
		lifecycleExpectation{
			kind:  EventFinalizationStarted,
			state: StateRunning,
		},
		lifecycleExpectation{
			kind:  EventFinalizationCompleted,
			state: StatePassed,
		},
		lifecycleExpectation{
			kind: EventRunCompleted, state: StateFailed,
			failure: FailureReporting,
		},
	)
}

func TestLifecycleControls(t *testing.T) {
	t.Parallel()

	t.Run("invalid plan", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		calls := 0

		result := runWithEventSink(
			t.Context(),
			Plan{},
			Config{},
			clock,
			func(Event) error {
				calls++

				return nil
			},
		)

		if !errors.Is(result.ExecutionError, ErrInvalidPlan) ||
			calls != 0 ||
			clock.reads != 0 {
			t.Fatal("invalid plan entered execution lifecycle")
		}
	})

	t.Run("no event sink", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		result := runWithEventSink(
			t.Context(),
			sequencePlan(
				sequenceCheck(
					"check",
					func(context.Context) error {
						clock.advance(time.Second)

						return nil
					},
				),
			),
			Config{},
			clock,
			nil,
		)

		if result.State != StatePassed ||
			result.Err() != nil ||
			result.Elapsed != time.Second {
			t.Fatal("unobserved execution contract changed")
		}
	})
}
