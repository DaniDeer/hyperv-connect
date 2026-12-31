package framework

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestEventPublisherBoundary(t *testing.T) {
	t.Parallel()

	t.Run("publisher-owned fields cannot be overridden", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		deliveries := 0

		publisher, err := newEventPublisher(
			"run-1234",
			"acceptance",
			clock,
			func(Event) error {
				deliveries++
				return nil
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		cases := []struct {
			name   string
			mutate func(*Event)
		}{
			{
				"execution identity",
				func(event *Event) {
					event.ExecutionID = "another-execution"
				},
			},
			{
				"plan identity",
				func(event *Event) {
					event.PlanID = "another-plan"
				},
			},
			{
				"sequence identity",
				func(event *Event) {
					event.Sequence = 42
				},
			},
			{
				"timestamp",
				func(event *Event) {
					event.Timestamp = clock.current
				},
			},
		}

		for _, test := range cases {
			t.Run(test.name, func(t *testing.T) {
				event := publisherEvent(
					EventRunStarted,
					StateRunning,
				)

				test.mutate(&event)

				if err := publisher.publish(event); !errors.Is(err, ErrInvalidEvent) {
					t.Errorf("publisher-owned field accepted: %v", err)
				}
			})
		}

		if deliveries != 0 ||
			clock.reads != 0 ||
			publisher.sequence != 0 {
			t.Fatal("invalid draft modified publication state")
		}

		if err := publisher.publish(
			publisherEvent(EventRunStarted, StateRunning),
		); err != nil {
			t.Fatal(err)
		}

		if publisher.sequence != 1 || deliveries != 1 {
			t.Fatal("invalid drafts consumed sequence identities")
		}
	})

	t.Run("invalid timestamp does not consume sequence", func(t *testing.T) {
		clock := newDeterministicExecutionClock()
		clock.current = time.Time{}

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

		if err := publisher.publish(started); !errors.Is(err, ErrInvalidEvent) {
			t.Error("zero timestamp accepted")
		}

		if publisher.sequence != 0 ||
			publisher.finished ||
			len(received) != 0 {
			t.Fatal("invalid timestamp modified publication state")
		}

		clock.advance(time.Second)

		if err := publisher.publish(started); err != nil {
			t.Fatalf("valid timestamp rejected: %v", err)
		}

		if len(received) != 1 || received[0].Sequence != 1 {
			t.Fatal("invalid timestamp consumed sequence identity")
		}
	})

	t.Run("invalid completion does not close event stream", func(t *testing.T) {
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

		if err := publisher.publish(
			publisherEvent(EventRunStarted, StateRunning),
		); err != nil {
			t.Fatal(err)
		}

		invalid := publisherEvent(
			EventRunCompleted,
			StateWaiting,
		)

		if err := publisher.publish(invalid); !errors.Is(err, ErrInvalidEvent) {
			t.Error("invalid completion accepted")
		}

		if publisher.finished || publisher.sequence != 1 {
			t.Fatal("invalid completion modified publication state")
		}

		if err := publisher.publish(
			publisherEvent(EventRunCompleted, StatePassed),
		); err != nil {
			t.Fatal(err)
		}

		if !publisher.finished ||
			len(received) != 2 ||
			received[1].Sequence != 2 {
			t.Fatal("valid completion not delivered")
		}
	})

	t.Run("failed completion delivery closes stream", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		failure := errors.New("terminal event delivery failed")

		calls := 0

		publisher, err := newEventPublisher(
			"run-1234",
			"acceptance",
			clock,
			func(event Event) error {
				calls++

				if event.Kind == EventRunCompleted {
					return failure
				}

				return nil
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		if err := publisher.publish(
			publisherEvent(EventRunStarted, StateRunning),
		); err != nil {
			t.Fatal(err)
		}

		completed := publisherEvent(
			EventRunCompleted,
			StatePassed,
		)

		if err := publisher.publish(completed); !errors.Is(err, failure) {
			t.Error("terminal sink failure not preserved")
		}

		if !publisher.finished || publisher.sequence != 2 {
			t.Fatal("attempted completion did not consume identity")
		}

		if err := publisher.publish(completed); !errors.Is(err, ErrInvalidEvent) {
			t.Error("terminal event retry accepted")
		}

		if calls != 2 {
			t.Fatal("terminal event delivered more than once")
		}
	})

	t.Run("backward clock movement preserves sequence ordering", func(t *testing.T) {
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

		if err := publisher.publish(
			publisherEvent(EventRunStarted, StateRunning),
		); err != nil {
			t.Fatal(err)
		}

		clock.advance(-time.Hour)

		if err := publisher.publish(
			publisherEvent(EventRunCompleted, StatePassed),
		); err != nil {
			t.Fatal(err)
		}

		if len(received) != 2 {
			t.Fatal("missing event observations")
		}

		if !received[1].Timestamp.Before(received[0].Timestamp) {
			t.Fatal("actual clock observation modified")
		}

		if received[0].Sequence != 1 ||
			received[1].Sequence != 2 {
			t.Fatal("clock movement affected publication ordering")
		}
	})

	t.Run("sequence exhaustion cannot wrap", func(t *testing.T) {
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

		publisher.sequence = ^uint64(0) - 1

		if err := publisher.publish(
			publisherStepEvent(EventStepStarted, StateRunning),
		); err != nil {
			t.Fatalf("maximum sequence rejected prematurely: %v", err)
		}

		if len(received) != 1 ||
			received[0].Sequence != ^uint64(0) {
			t.Fatal("maximum sequence not preserved")
		}

		reads := clock.reads

		if err := publisher.publish(
			publisherEvent(EventRunCompleted, StatePassed),
		); !errors.Is(err, ErrInvalidEvent) {
			t.Error("sequence overflow accepted")
		}

		if len(received) != 1 ||
			publisher.sequence != ^uint64(0) ||
			clock.reads != reads {
			t.Fatal("exhausted sequence modified publication state")
		}
	})

	t.Run("reentrant event sink cannot publish recursively", func(t *testing.T) {
		clock := newDeterministicExecutionClock()

		var publisher *eventPublisher

		calls := 0

		sink := func(Event) error {
			calls++

			err := publisher.publish(
				publisherStepEvent(
					EventStepStarted,
					StateRunning,
				),
			)

			if !errors.Is(err, ErrInvalidEvent) {
				t.Errorf("reentrant publication accepted: %v", err)
			}

			return nil
		}

		var err error

		publisher, err = newEventPublisher(
			"run-1234",
			"acceptance",
			clock,
			sink,
		)
		if err != nil {
			t.Fatal(err)
		}

		if err := publisher.publish(
			publisherEvent(EventRunStarted, StateRunning),
		); err != nil {
			t.Fatal(err)
		}

		if err := publisher.publish(
			publisherEvent(EventRunCompleted, StatePassed),
		); err != nil {
			t.Fatal(err)
		}

		if calls != 2 ||
			publisher.sequence != 2 ||
			publisher.delivering {
			t.Fatal("reentrant publication corrupted publisher state")
		}
	})

	t.Run("independent concurrent event publishers", func(t *testing.T) {
		for index := range 8 {
			t.Run(fmt.Sprintf("execution-%d", index), func(t *testing.T) {
				t.Parallel()

				identity, err := newExecutionID()
				if err != nil {
					t.Fatal(err)
				}

				clock := newDeterministicExecutionClock()

				var received []Event

				publisher, err := newEventPublisher(
					identity,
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

				if err := publisher.publish(
					publisherEvent(EventRunStarted, StateRunning),
				); err != nil {
					t.Fatal(err)
				}

				if err := publisher.publish(
					publisherEvent(EventRunCompleted, StatePassed),
				); err != nil {
					t.Fatal(err)
				}

				if len(received) != 2 {
					t.Fatal("incomplete independent event stream")
				}

				for eventIndex, event := range received {
					if event.ExecutionID != identity ||
						event.PlanID != "acceptance" ||
						event.Sequence != uint64(eventIndex+1) {
						t.Fatal("independent publication state corrupted")
					}

					requireValidEvent(t, event)
				}
			})
		}
	})
}
