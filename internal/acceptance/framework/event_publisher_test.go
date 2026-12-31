package framework

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func publisherEvent(kind EventKind, state State) Event {
	return Event{
		Kind:  kind,
		Title: "Acceptance observation",
		State: state,
	}
}

func publisherStepEvent(kind EventKind, state State) Event {
	event := publisherEvent(kind, state)

	event.StepID = "operation"
	event.ParentStepID = "group"

	return event
}

func TestEventPublisherIdentity(t *testing.T) {
	t.Parallel()

	const executions = 32

	seen := make(map[string]struct{}, executions)

	for range executions {
		identity, err := newExecutionID()
		if err != nil {
			t.Fatal(err)
		}

		if !validIdentity(identity) {
			t.Errorf("invalid generated execution identity: %q", identity)
		}

		if !strings.HasPrefix(identity, "run-") ||
			len(identity) != 36 {
			t.Error("unexpected execution identity format")
		}

		if _, exists := seen[identity]; exists {
			t.Error("duplicate generated execution identity")
		}

		seen[identity] = struct{}{}
	}
}

func TestEventPublisherSequence(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	var received []Event

	publisher, err := newEventPublisher(
		"run-1234",
		"acceptance",
		clock,
		func(event Event) error {
			received = append(received, event)
			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	started := publisherEvent(
		EventRunStarted,
		StateRunning,
	)

	stepStarted := publisherStepEvent(
		EventStepStarted,
		StateRunning,
	)

	stepCompleted := publisherStepEvent(
		EventStepCompleted,
		StatePassed,
	)
	stepCompleted.Elapsed = 2 * time.Second

	completed := publisherEvent(
		EventRunCompleted,
		StatePassed,
	)
	completed.Elapsed = 3 * time.Second

	drafts := []Event{
		started,
		stepStarted,
		stepCompleted,
		completed,
	}

	for index, draft := range drafts {
		before := draft

		expectedTimestamp := clock.current

		if err := publisher.publish(draft); err != nil {
			t.Fatalf("valid observation rejected: %v", err)
		}

		if draft != before {
			t.Fatal("publication modified source observation")
		}

		if len(received) != index+1 {
			t.Fatal("event was not delivered synchronously")
		}

		event := received[index]

		if event.ExecutionID != "run-1234" ||
			event.PlanID != "acceptance" ||
			event.Sequence != uint64(index+1) {
			t.Fatal("incorrect event correlation identity")
		}

		if event.Timestamp != expectedTimestamp {
			t.Fatal("incorrect event timestamp")
		}

		expected := before

		expected.ExecutionID = "run-1234"
		expected.PlanID = "acceptance"
		expected.Sequence = uint64(index + 1)
		expected.Timestamp = expectedTimestamp

		if event != expected {
			t.Error("publication altered observation payload")
		}

		requireValidEvent(t, event)

		clock.advance(time.Second)
	}

	if clock.reads != len(drafts) {
		t.Errorf("unexpected timestamp acquisition count: %d", clock.reads)
	}
}

func TestEventPublisherSinkFailure(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	failure := errors.New("original event sink failure")

	var received []Event

	publisher, err := newEventPublisher(
		"run-1234",
		"acceptance",
		clock,
		func(event Event) error {
			received = append(received, event)

			if len(received) == 1 {
				return failure
			}

			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	err = publisher.publish(
		publisherEvent(
			EventRunStarted,
			StateRunning,
		),
	)

	if !errors.Is(err, failure) {
		t.Errorf("original sink failure lost: %v", err)
	}

	err = publisher.publish(
		publisherEvent(
			EventRunCompleted,
			StateFailed,
		),
	)

	// A failed run requires a classified failure.
	if !errors.Is(err, ErrInvalidEvent) {
		t.Errorf("invalid completion accepted: %v", err)
	}

	completed := publisherEvent(
		EventRunCompleted,
		StateFailed,
	)
	completed.Failure = FailureReporting

	if err := publisher.publish(completed); err != nil {
		t.Fatalf("valid completion rejected: %v", err)
	}

	if len(received) != 2 {
		t.Fatalf("unexpected delivery count: %d", len(received))
	}

	if received[0].Sequence != 1 ||
		received[1].Sequence != 2 {
		t.Fatal("sequence reused or consumed by rejected event")
	}

	if received[0].Kind != EventRunStarted ||
		received[1].Kind != EventRunCompleted {
		t.Fatal("event retried or reordered")
	}
}

func TestEventPublisherRunBoundaries(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	var received []Event

	publisher, err := newEventPublisher(
		"run-1234",
		"acceptance",
		clock,
		func(event Event) error {
			received = append(received, event)
			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	step := publisherStepEvent(
		EventStepStarted,
		StateRunning,
	)

	if err := publisher.publish(step); !errors.Is(err, ErrInvalidEvent) {
		t.Error("step accepted before run start")
	}

	started := publisherEvent(
		EventRunStarted,
		StateRunning,
	)

	if err := publisher.publish(started); err != nil {
		t.Fatalf("run start rejected: %v", err)
	}

	if err := publisher.publish(started); !errors.Is(err, ErrInvalidEvent) {
		t.Error("duplicate run start accepted")
	}

	completed := publisherEvent(
		EventRunCompleted,
		StatePassed,
	)

	if err := publisher.publish(completed); err != nil {
		t.Fatalf("run completion rejected: %v", err)
	}

	if err := publisher.publish(completed); !errors.Is(err, ErrInvalidEvent) {
		t.Error("duplicate run completion accepted")
	}

	if err := publisher.publish(step); !errors.Is(err, ErrInvalidEvent) {
		t.Error("step accepted after run completion")
	}

	if len(received) != 2 {
		t.Fatalf("unexpected event delivery count: %d", len(received))
	}

	if received[0].Sequence != 1 ||
		received[1].Sequence != 2 {
		t.Fatal("rejected observations consumed sequence identities")
	}
}

func TestEventPublisherControls(t *testing.T) {
	t.Parallel()

	clock := newDeterministicExecutionClock()

	deliveries := 0

	sink := func(Event) error {
		deliveries++
		return nil
	}

	cases := []struct {
		executionID string
		planID      string
		clock       executionClock
		sink        eventSink
	}{
		{"", "acceptance", clock, sink},
		{"run-1234", "", clock, sink},
		{"../invalid", "acceptance", clock, sink},
		{"run-1234", "INVALID", clock, sink},
		{"run-1234", "acceptance", nil, sink},
		{"run-1234", "acceptance", clock, nil},
	}

	for _, test := range cases {
		publisher, err := newEventPublisher(
			test.executionID,
			test.planID,
			test.clock,
			test.sink,
		)

		if publisher != nil || !errors.Is(err, ErrInvalidEvent) {
			t.Error("invalid publisher dependencies accepted")
		}
	}

	publisher, err := newEventPublisher(
		"run-1234",
		"acceptance",
		clock,
		sink,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := publisher.publish(Event{}); !errors.Is(err, ErrInvalidEvent) {
		t.Error("invalid observation accepted")
	}

	if deliveries != 0 {
		t.Fatal("invalid observation delivered to sink")
	}

	if clock.reads != 0 {
		t.Fatal("invalid publisher or unknown event acquired time")
	}
}
