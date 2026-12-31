package framework

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestEventBoundary(t *testing.T) {
	t.Parallel()

	t.Run("maximum valid identities", func(t *testing.T) {
		event := stepEventFixture(
			EventStepStarted,
			StateRunning,
		)

		event.ExecutionID = strings.Repeat("a", maxIdentityLength)
		event.PlanID = strings.Repeat("b", maxIdentityLength)
		event.StepID = strings.Repeat("c", maxIdentityLength)
		event.ParentStepID = strings.Repeat("d", maxIdentityLength)

		requireValidEvent(t, event)
	})

	t.Run("oversized identities", func(t *testing.T) {
		oversized := strings.Repeat("x", maxIdentityLength+1)

		cases := []struct {
			name   string
			mutate func(*Event)
		}{
			{
				"execution",
				func(event *Event) {
					event.ExecutionID = oversized
				},
			},
			{
				"plan",
				func(event *Event) {
					event.PlanID = oversized
				},
			},
			{
				"step",
				func(event *Event) {
					event.StepID = oversized
				},
			},
			{
				"parent",
				func(event *Event) {
					event.ParentStepID = oversized
				},
			},
		}

		for _, test := range cases {
			t.Run(test.name, func(t *testing.T) {
				event := stepEventFixture(
					EventStepStarted,
					StateRunning,
				)

				test.mutate(&event)

				if err := event.Validate(); !errors.Is(err, ErrInvalidEvent) {
					t.Errorf("oversized identity accepted: %v", err)
				}
			})
		}
	})

	t.Run("maximum presentation text lengths", func(t *testing.T) {
		event := stepEventFixture(
			EventStepWaiting,
			StateWaiting,
		)

		event.Title = strings.Repeat("é", maxTitleLength/2)
		event.Observation.Message = strings.Repeat("x", maxTitleLength)

		requireValidEvent(t, event)

		event = stepEventFixture(
			EventStepCompleted,
			StateSkipped,
		)

		event.SkipReason = strings.Repeat("x", maxReasonLength)

		requireValidEvent(t, event)
	})

	t.Run("invalid presentation text", func(t *testing.T) {
		invalid := []string{
			"",
			"   ",
			"line\nbreak",
			"carriage\rreturn",
			"\x1b[31m",
			"hidden\u200bcharacter",
			"direction\u202eoverride",
			string([]byte{0xff}),
		}

		for _, value := range invalid {
			title := stepEventFixture(
				EventStepStarted,
				StateRunning,
			)

			title.Title = value

			if err := title.Validate(); !errors.Is(err, ErrInvalidEvent) {
				t.Errorf("invalid title accepted: %q", value)
			}

			waiting := stepEventFixture(
				EventStepWaiting,
				StateWaiting,
			)

			waiting.Observation.Message = value

			if err := waiting.Validate(); !errors.Is(err, ErrInvalidEvent) {
				t.Errorf("invalid wait message accepted: %q", value)
			}

			skipped := stepEventFixture(
				EventStepCompleted,
				StateSkipped,
			)

			skipped.SkipReason = value

			if err := skipped.Validate(); !errors.Is(err, ErrInvalidEvent) {
				t.Errorf("invalid skip reason accepted: %q", value)
			}
		}
	})

	t.Run("oversized presentation text", func(t *testing.T) {
		title := stepEventFixture(
			EventStepStarted,
			StateRunning,
		)
		title.Title = strings.Repeat("x", maxTitleLength+1)

		waiting := stepEventFixture(
			EventStepWaiting,
			StateWaiting,
		)
		waiting.Observation.Message = strings.Repeat(
			"x",
			maxTitleLength+1,
		)

		skipped := stepEventFixture(
			EventStepCompleted,
			StateSkipped,
		)
		skipped.SkipReason = strings.Repeat("x", maxReasonLength+1)

		for _, event := range []Event{title, waiting, skipped} {
			if err := event.Validate(); !errors.Is(err, ErrInvalidEvent) {
				t.Errorf("oversized text accepted for %s", event.Kind)
			}
		}
	})

	t.Run("complete event state matrix", func(t *testing.T) {
		cases := []struct {
			kind    EventKind
			allowed []State
		}{
			{EventRunStarted, []State{StateRunning}},
			{EventRunCompleted, []State{
				StatePassed,
				StateFailed,
				StateCancelled,
			}},
			{EventStepStarted, []State{StateRunning}},
			{EventStepWaiting, []State{StateWaiting}},
			{EventStepResumed, []State{StateRunning}},
			{EventStepCompleted, []State{
				StatePassed,
				StateFailed,
				StateCancelled,
				StateSkipped,
				StateNotRun,
			}},
			{EventFinalizationStarted, []State{StateRunning}},
			{EventFinalizationCompleted, []State{
				StatePassed,
				StateFailed,
			}},
		}

		states := []State{
			"",
			"unknown",
			StatePending,
			StateRunning,
			StateWaiting,
			StatePassed,
			StateFailed,
			StateCancelled,
			StateSkipped,
			StateNotRun,
		}

		for _, test := range cases {
			for _, state := range states {
				event := eventFixture(test.kind, state)

				switch test.kind {
				case EventStepStarted,
					EventStepWaiting,
					EventStepResumed,
					EventStepCompleted:
					event.StepID = "operation"
				}

				if test.kind == EventStepWaiting {
					event.Observation = WaitObservation{
						Message: "Waiting for dependency",
					}
				}

				switch state {
				case StateFailed:
					event.Failure = FailureTechnical

				case StateCancelled:
					event.Failure = FailureCancellation

				case StateSkipped:
					event.SkipReason = "Not applicable"
				}

				expected := false

				for _, allowed := range test.allowed {
					if state == allowed {
						expected = true
						break
					}
				}

				err := event.Validate()

				if expected && err != nil {
					t.Errorf(
						"valid event rejected: %s/%s: %v",
						test.kind, state, err,
					)
				}

				if !expected && !errors.Is(err, ErrInvalidEvent) {
					t.Errorf(
						"invalid event accepted: %s/%s",
						test.kind, state,
					)
				}
			}
		}
	})

	t.Run("non-step events reject parent identities", func(t *testing.T) {
		for _, kind := range []EventKind{
			EventRunStarted,
			EventFinalizationStarted,
		} {
			event := eventFixture(kind, StateRunning)

			event.ParentStepID = "group"

			if err := event.Validate(); !errors.Is(err, ErrInvalidEvent) {
				t.Errorf("unexpected parent accepted for %s", kind)
			}
		}
	})

	t.Run("maximum sequence and duration", func(t *testing.T) {
		event := stepEventFixture(
			EventStepCompleted,
			StatePassed,
		)

		event.Sequence = ^uint64(0)
		event.Elapsed = time.Duration(1<<63 - 1)

		requireValidEvent(t, event)
	})

	t.Run("descriptive observation deadlines", func(t *testing.T) {
		event := stepEventFixture(
			EventStepWaiting,
			StateWaiting,
		)

		event.Observation.Message = "Observed dependency"

		for _, deadline := range []time.Time{
			{},
			event.Timestamp.Add(-time.Hour),
			event.Timestamp,
			event.Timestamp.Add(time.Hour),
		} {
			event.Observation.Deadline = deadline

			requireValidEvent(t, event)
		}
	})

	t.Run("stable failure classification identities", func(t *testing.T) {
		cases := []struct {
			class FailureClass
			name  string
		}{
			{FailureNone, ""},
			{FailureTechnical, "technical"},
			{FailureCancellation, "cancellation"},
			{FailureDeadline, "deadline"},
			{FailureProgress, "progress"},
			{FailureFinalization, "finalization"},
			{FailureReporting, "reporting"},
		}

		for _, test := range cases {
			if string(test.class) != test.name {
				t.Errorf(
					"unstable failure classification: got %q want %q",
					test.class,
					test.name,
				)
			}
		}
	})

	t.Run("validation does not disclose rejected payloads", func(t *testing.T) {
		const privateValue = "private-test-value"

		event := stepEventFixture(
			EventStepWaiting,
			StateWaiting,
		)

		event.Observation.Message = privateValue + "\n"

		err := event.Validate()

		if !errors.Is(err, ErrInvalidEvent) {
			t.Fatal("invalid observation accepted")
		}

		if strings.Contains(err.Error(), privateValue) {
			t.Fatal("validation disclosed rejected event payload")
		}

		event = stepEventFixture(
			EventStepCompleted,
			StateFailed,
		)

		event.Failure = FailureClass(privateValue)

		err = event.Validate()

		if !errors.Is(err, ErrInvalidEvent) {
			t.Fatal("arbitrary failure classification accepted")
		}

		if strings.Contains(err.Error(), privateValue) {
			t.Fatal("validation disclosed rejected failure classification")
		}
	})

	t.Run("event snapshots remain independently valid", func(t *testing.T) {
		original := stepEventFixture(
			EventStepWaiting,
			StateWaiting,
		)

		original.Observation = WaitObservation{
			Message: "Original observation",
		}

		changed := original
		changed.Observation.Message = "Changed observation"
		changed.Sequence++

		requireValidEvent(t, original)
		requireValidEvent(t, changed)

		if original.Observation.Message != "Original observation" ||
			original.Sequence != 1 {
			t.Fatal("event modification changed independent snapshot")
		}
	})
}
