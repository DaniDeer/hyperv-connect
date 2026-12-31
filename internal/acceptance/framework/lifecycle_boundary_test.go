package framework

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestLifecycleBoundary(t *testing.T) {
	t.Parallel()

	t.Run("invalid configuration", func(t *testing.T) {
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

		plan.Finalize = func(context.Context) error {
			calls++

			return nil
		}

		result := runWithEventSink(
			t.Context(),
			plan,
			Config{},
			clock,
			func(Event) error {
				calls++

				return nil
			},
		)

		if !errors.Is(result.ExecutionError, ErrInvalidConfig) ||
			result.State != StateFailed ||
			calls != 0 ||
			clock.reads != 0 {
			t.Fatal("invalid configuration entered observed execution")
		}
	})

	t.Run("pre-cancelled execution", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		var events []Event

		finalizations := 0

		plan := sequencePlan(
			sequenceGroup(
				"group",
				sequenceCheck(
					"child",
					func(context.Context) error {
						t.Error("cancelled operation executed")

						return nil
					},
				),
			),
		)

		plan.Finalize = func(cleanup context.Context) error {
			finalizations++

			return cleanup.Err()
		}

		result := runWithEventSink(
			ctx,
			plan,
			Config{FinalizationBudget: time.Minute},
			clock,
			func(event Event) error {
				events = append(events, event)

				return nil
			},
		)

		if result.State != StateCancelled ||
			result.FinalizationError != nil ||
			finalizations != 1 {
			t.Fatalf("invalid cancellation lifecycle: %v", result.Err())
		}

		requireLifecycleEvents(t, plan, events,
			lifecycleExpectation{
				kind:  EventRunStarted,
				state: StateRunning,
			},
			lifecycleExpectation{
				kind: EventStepCompleted,
				step: "group", state: StateNotRun,
			},
			lifecycleExpectation{
				kind: EventStepCompleted,
				step: "child", parent: "group",
				state: StateNotRun,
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
				kind:    EventRunCompleted,
				state:   StateCancelled,
				failure: FailureCancellation,
			},
		)
	})

	t.Run("deadline classification", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		var events []Event

		plan := sequencePlan(
			sequenceCheck(
				"deadline",
				func(context.Context) error {
					return context.DeadlineExceeded
				},
			),
		)

		result := runWithEventSink(
			t.Context(),
			plan,
			Config{},
			clock,
			func(event Event) error {
				events = append(events, event)

				return nil
			},
		)

		if result.State != StateFailed ||
			!errors.Is(result.Err(), context.DeadlineExceeded) {
			t.Fatal("deadline failure was not preserved")
		}

		requireLifecycleEvents(t, plan, events,
			lifecycleExpectation{
				kind:  EventRunStarted,
				state: StateRunning,
			},
			lifecycleExpectation{
				kind: EventStepStarted,
				step: "deadline", state: StateRunning,
			},
			lifecycleExpectation{
				kind: EventStepCompleted,
				step: "deadline", state: StateFailed,
				failure: FailureDeadline,
			},
			lifecycleExpectation{
				kind:    EventRunCompleted,
				state:   StateFailed,
				failure: FailureDeadline,
			},
		)
	})

	t.Run("invalid progress classification", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		var events []Event

		plan := sequencePlan(
			Step{
				ID:    "progress",
				Title: "Progress contract",
				Operation: func(
					_ context.Context,
					progress Progress,
				) error {
					// Deliberately ignore the invalid transition.
					_ = progress.Resume()

					return nil
				},
			},
		)

		result := runWithEventSink(
			t.Context(),
			plan,
			Config{},
			clock,
			func(event Event) error {
				events = append(events, event)

				return nil
			},
		)

		if result.State != StateFailed ||
			!errors.Is(result.Err(), ErrInvalidProgress) {
			t.Fatal("progress contract violation was lost")
		}

		requireLifecycleEvents(t, plan, events,
			lifecycleExpectation{
				kind:  EventRunStarted,
				state: StateRunning,
			},
			lifecycleExpectation{
				kind: EventStepStarted,
				step: "progress", state: StateRunning,
			},
			lifecycleExpectation{
				kind: EventStepCompleted,
				step: "progress", state: StateFailed,
				failure: FailureProgress,
			},
			lifecycleExpectation{
				kind:    EventRunCompleted,
				state:   StateFailed,
				failure: FailureProgress,
			},
		)
	})

	t.Run("terminal publication failure", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		failure := errors.New("terminal publication failed")

		var events []Event

		plan := sequencePlan(
			sequenceCheck(
				"check",
				func(context.Context) error {
					return nil
				},
			),
		)

		result := runWithEventSink(
			t.Context(),
			plan,
			Config{},
			clock,
			func(event Event) error {
				events = append(events, event)

				if event.Kind == EventRunCompleted {
					return failure
				}

				return nil
			},
		)

		if result.State != StateFailed ||
			!errors.Is(result.ReporterError, failure) ||
			result.ExecutionError != nil {
			t.Fatal("terminal reporting failure was not retained")
		}

		requireLifecycleEvents(t, plan, events,
			lifecycleExpectation{
				kind:  EventRunStarted,
				state: StateRunning,
			},
			lifecycleExpectation{
				kind: EventStepStarted,
				step: "check", state: StateRunning,
			},
			lifecycleExpectation{
				kind: EventStepCompleted,
				step: "check", state: StatePassed,
			},
			lifecycleExpectation{
				kind:  EventRunCompleted,
				state: StatePassed,
			},
		)
	})

	t.Run("serialized concurrent progress", func(t *testing.T) {
		var events []Event
		var retained Progress

		waiting := make(chan struct{})
		release := make(chan struct{})

		plan := sequencePlan(
			Step{
				ID:    "concurrent",
				Title: "Concurrent progress",
				Operation: func(
					_ context.Context,
					progress Progress,
				) error {
					retained = progress

					waitDone := make(chan error, 1)

					go func() {
						waitDone <- progress.Wait(
							WaitObservation{
								Message: "Waiting",
							},
						)
					}()

					select {
					case <-waiting:
					case err := <-waitDone:
						return errors.Join(
							errors.New("missing synchronous wait event"),
							err,
						)
					}

					resumeStarted := make(chan struct{})
					resumeDone := make(chan error, 1)

					go func() {
						close(resumeStarted)

						resumeDone <- progress.Resume()
					}()

					<-resumeStarted

					close(release)

					return errors.Join(
						<-waitDone,
						<-resumeDone,
					)
				},
			},
		)

		result := runWithEventSink(
			t.Context(),
			plan,
			Config{},
			systemClock{},
			func(event Event) error {
				if event.Kind == EventStepWaiting {
					close(waiting)
					<-release
				}

				events = append(events, event)

				return nil
			},
		)

		if result.State != StatePassed || result.Err() != nil {
			t.Fatalf("concurrent progress failed: %v", result.Err())
		}

		expected := []EventKind{
			EventRunStarted,
			EventStepStarted,
			EventStepWaiting,
			EventStepResumed,
			EventStepCompleted,
			EventRunCompleted,
		}

		if len(events) != len(expected) {
			t.Fatalf("unexpected event count: %d", len(events))
		}

		for index, event := range events {
			if event.Kind != expected[index] ||
				event.Sequence != uint64(index+1) {
				t.Fatalf("invalid event ordering at index %d", index)
			}

			if err := event.Validate(); err != nil {
				t.Fatal(err)
			}
		}

		if err := retained.Wait(WaitObservation{
			Message: "Late observation",
		}); !errors.Is(err, ErrProgressClosed) {
			t.Fatal("late wait was accepted")
		}

		if err := retained.Resume(); !errors.Is(err, ErrProgressClosed) {
			t.Fatal("late resume was accepted")
		}

		if len(events) != len(expected) {
			t.Fatal("closed progress produced additional events")
		}
	})

	t.Run("independent execution identities", func(t *testing.T) {
		plan := sequencePlan(
			sequenceSkip("optional"),
		)

		identities := make(map[string]struct{})

		for range 2 {
			var events []Event

			result := runWithEventSink(
				t.Context(),
				plan,
				Config{},
				newDeterministicExecutionClock(),
				func(event Event) error {
					events = append(events, event)

					return nil
				},
			)

			if result.State != StatePassed ||
				result.Err() != nil {
				t.Fatal("independent execution failed")
			}

			requireLifecycleEvents(t, plan, events,
				lifecycleExpectation{
					kind:  EventRunStarted,
					state: StateRunning,
				},
				lifecycleExpectation{
					kind: EventStepCompleted,
					step: "optional", state: StateSkipped,
				},
				lifecycleExpectation{
					kind:  EventRunCompleted,
					state: StatePassed,
				},
			)

			identities[events[0].ExecutionID] = struct{}{}
		}

		if len(identities) != 2 {
			t.Fatal("independent executions shared an identity")
		}
	})
}
