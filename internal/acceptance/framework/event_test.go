package framework

import (
	"errors"
	"testing"
	"time"
)

func eventFixture(kind EventKind, state State) Event {
	return Event{
		ExecutionID: "run-1234",
		PlanID:      "acceptance",
		Sequence:    1,
		Kind:        kind,
		Title:       "Acceptance observation",
		State:       state,
		Timestamp: time.Date(
			2030, time.January, 1,
			0, 0, 0, 0,
			time.UTC,
		),
	}
}

func stepEventFixture(kind EventKind, state State) Event {
	event := eventFixture(kind, state)

	event.StepID = "operation"
	event.ParentStepID = "group"

	return event
}

func requireValidEvent(t *testing.T, event Event) {
	t.Helper()

	before := event

	if err := event.Validate(); err != nil {
		t.Errorf(
			"valid event rejected: kind=%s state=%s error=%v",
			event.Kind,
			event.State,
			err,
		)
	}

	if event != before {
		t.Error("event validation modified observation")
	}
}

func TestEventKindContract(t *testing.T) {
	t.Parallel()

	cases := []struct {
		kind EventKind
		name string
	}{
		{EventRunStarted, "run-started"},
		{EventRunCompleted, "run-completed"},
		{EventStepStarted, "step-started"},
		{EventStepWaiting, "step-waiting"},
		{EventStepResumed, "step-resumed"},
		{EventStepCompleted, "step-completed"},
		{EventFinalizationStarted, "finalization-started"},
		{EventFinalizationCompleted, "finalization-completed"},
	}

	for _, test := range cases {
		if string(test.kind) != test.name {
			t.Errorf("unstable event identity: %s", test.kind)
		}

		if !test.kind.Valid() {
			t.Errorf("known event kind rejected: %s", test.kind)
		}
	}
}

func TestRunEventContract(t *testing.T) {
	t.Parallel()

	started := eventFixture(
		EventRunStarted,
		StateRunning,
	)

	requireValidEvent(t, started)

	passed := eventFixture(
		EventRunCompleted,
		StatePassed,
	)
	passed.Sequence = 2
	passed.Elapsed = 5 * time.Second

	requireValidEvent(t, passed)

	failed := eventFixture(
		EventRunCompleted,
		StateFailed,
	)
	failed.Sequence = 3
	failed.Elapsed = 4 * time.Second
	failed.Failure = FailureTechnical

	requireValidEvent(t, failed)

	cancelled := eventFixture(
		EventRunCompleted,
		StateCancelled,
	)
	cancelled.Sequence = 4
	cancelled.Failure = FailureCancellation

	requireValidEvent(t, cancelled)

	for _, failure := range []FailureClass{
		FailureDeadline,
		FailureProgress,
		FailureFinalization,
		FailureReporting,
	} {
		failed.Failure = failure

		requireValidEvent(t, failed)
	}
}

func TestStepEventContract(t *testing.T) {
	t.Parallel()

	started := stepEventFixture(
		EventStepStarted,
		StateRunning,
	)

	requireValidEvent(t, started)

	root := started
	root.ParentStepID = ""

	requireValidEvent(t, root)

	waiting := stepEventFixture(
		EventStepWaiting,
		StateWaiting,
	)
	waiting.Elapsed = time.Second
	waiting.Observation = WaitObservation{
		Message:  "Waiting for dependency",
		Deadline: waiting.Timestamp.Add(time.Minute),
	}

	requireValidEvent(t, waiting)

	withoutDeadline := waiting
	withoutDeadline.Observation.Deadline = time.Time{}

	requireValidEvent(t, withoutDeadline)

	resumed := stepEventFixture(
		EventStepResumed,
		StateRunning,
	)
	resumed.Elapsed = 2 * time.Second

	requireValidEvent(t, resumed)

	passed := stepEventFixture(
		EventStepCompleted,
		StatePassed,
	)
	passed.Elapsed = 3 * time.Second

	requireValidEvent(t, passed)

	failed := stepEventFixture(
		EventStepCompleted,
		StateFailed,
	)
	failed.Elapsed = 4 * time.Second
	failed.Failure = FailureProgress

	requireValidEvent(t, failed)

	cancelled := stepEventFixture(
		EventStepCompleted,
		StateCancelled,
	)
	cancelled.Failure = FailureCancellation

	requireValidEvent(t, cancelled)

	skipped := stepEventFixture(
		EventStepCompleted,
		StateSkipped,
	)
	skipped.SkipReason = "Not applicable"

	requireValidEvent(t, skipped)

	notRun := stepEventFixture(
		EventStepCompleted,
		StateNotRun,
	)

	requireValidEvent(t, notRun)
}

func TestFinalizationEventContract(t *testing.T) {
	t.Parallel()

	started := eventFixture(
		EventFinalizationStarted,
		StateRunning,
	)

	requireValidEvent(t, started)

	passed := eventFixture(
		EventFinalizationCompleted,
		StatePassed,
	)
	passed.Elapsed = time.Second

	requireValidEvent(t, passed)

	failed := eventFixture(
		EventFinalizationCompleted,
		StateFailed,
	)
	failed.Elapsed = 2 * time.Second
	failed.Failure = FailureFinalization

	requireValidEvent(t, failed)

	failed.Failure = FailureDeadline

	requireValidEvent(t, failed)
}

func TestEventControls(t *testing.T) {
	t.Parallel()

	for _, kind := range []EventKind{
		"",
		"unknown",
		"RUN-STARTED",
	} {
		if kind.Valid() {
			t.Errorf("unknown event kind accepted: %q", kind)
		}
	}

	if err := (Event{}).Validate(); !errors.Is(err, ErrInvalidEvent) {
		t.Error("zero event accepted")
	}

	cases := []struct {
		name   string
		mutate func(*Event)
	}{
		{
			"missing execution identity",
			func(event *Event) {
				event.ExecutionID = ""
			},
		},
		{
			"invalid execution identity",
			func(event *Event) {
				event.ExecutionID = "../invalid"
			},
		},
		{
			"missing plan identity",
			func(event *Event) {
				event.PlanID = ""
			},
		},
		{
			"zero sequence",
			func(event *Event) {
				event.Sequence = 0
			},
		},
		{
			"unknown event kind",
			func(event *Event) {
				event.Kind = "unknown"
			},
		},
		{
			"missing step identity",
			func(event *Event) {
				event.StepID = ""
			},
		},
		{
			"invalid step identity",
			func(event *Event) {
				event.StepID = "INVALID"
			},
		},
		{
			"self parent",
			func(event *Event) {
				event.ParentStepID = event.StepID
			},
		},
		{
			"invalid parent identity",
			func(event *Event) {
				event.ParentStepID = "invalid--parent"
			},
		},
		{
			"missing title",
			func(event *Event) {
				event.Title = ""
			},
		},
		{
			"invalid title",
			func(event *Event) {
				event.Title = "invalid\nmessage"
			},
		},
		{
			"missing timestamp",
			func(event *Event) {
				event.Timestamp = time.Time{}
			},
		},
		{
			"negative elapsed duration",
			func(event *Event) {
				event.Elapsed = -time.Second
			},
		},
		{
			"invalid state",
			func(event *Event) {
				event.State = ""
			},
		},
		{
			"completed event with active state",
			func(event *Event) {
				event.State = StateRunning
			},
		},
		{
			"successful event with failure",
			func(event *Event) {
				event.Failure = FailureTechnical
			},
		},
		{
			"failed event without classification",
			func(event *Event) {
				event.State = StateFailed
			},
		},
		{
			"unknown failure classification",
			func(event *Event) {
				event.State = StateFailed
				event.Failure = "arbitrary-error-text"
			},
		},
		{
			"cancelled event without cancellation classification",
			func(event *Event) {
				event.State = StateCancelled
				event.Failure = FailureTechnical
			},
		},
		{
			"failed event with cancellation classification",
			func(event *Event) {
				event.State = StateFailed
				event.Failure = FailureCancellation
			},
		},
		{
			"unexpected wait observation",
			func(event *Event) {
				event.Observation = WaitObservation{
					Message: "Unexpected observation",
				}
			},
		},
		{
			"unexpected observation deadline",
			func(event *Event) {
				event.Observation.Deadline = event.Timestamp
			},
		},
		{
			"unexpected skip reason",
			func(event *Event) {
				event.SkipReason = "Unexpected reason"
			},
		},
		{
			"skipped event without reason",
			func(event *Event) {
				event.State = StateSkipped
			},
		},
		{
			"skipped event with elapsed duration",
			func(event *Event) {
				event.State = StateSkipped
				event.SkipReason = "Not applicable"
				event.Elapsed = time.Second
			},
		},
		{
			"unreached event with elapsed duration",
			func(event *Event) {
				event.State = StateNotRun
				event.Elapsed = time.Second
			},
		},
		{
			"waiting event without observation",
			func(event *Event) {
				event.Kind = EventStepWaiting
				event.State = StateWaiting
			},
		},
		{
			"waiting event with wrong state",
			func(event *Event) {
				event.Kind = EventStepWaiting
				event.Observation = WaitObservation{
					Message: "Waiting",
				}
			},
		},
		{
			"started event with elapsed time",
			func(event *Event) {
				event.Kind = EventStepStarted
				event.State = StateRunning
				event.Elapsed = time.Second
			},
		},
		{
			"run event with step identity",
			func(event *Event) {
				event.Kind = EventRunCompleted
			},
		},
		{
			"invalid finalization state",
			func(event *Event) {
				event.Kind = EventFinalizationCompleted
				event.StepID = ""
				event.ParentStepID = ""
				event.State = StateCancelled
				event.Failure = FailureCancellation
			},
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			event := stepEventFixture(
				EventStepCompleted,
				StatePassed,
			)

			test.mutate(&event)

			if err := event.Validate(); !errors.Is(err, ErrInvalidEvent) {
				t.Errorf("invalid event accepted: %v", err)
			}
		})
	}
}
