package framework

import (
	"errors"
	"fmt"
	"time"
)

// ErrInvalidEvent identifies an invalid structured execution event.
var ErrInvalidEvent = errors.New("invalid execution event")

// EventKind identifies a framework lifecycle observation.
type EventKind string

const (
	EventRunStarted            EventKind = "run-started"
	EventRunCompleted          EventKind = "run-completed"
	EventStepStarted           EventKind = "step-started"
	EventStepWaiting           EventKind = "step-waiting"
	EventStepResumed           EventKind = "step-resumed"
	EventStepCompleted         EventKind = "step-completed"
	EventFinalizationStarted   EventKind = "finalization-started"
	EventFinalizationCompleted EventKind = "finalization-completed"
)

// Valid reports whether the event kind belongs to the event contract.
func (k EventKind) Valid() bool {
	switch k {
	case EventRunStarted,
		EventRunCompleted,
		EventStepStarted,
		EventStepWaiting,
		EventStepResumed,
		EventStepCompleted,
		EventFinalizationStarted,
		EventFinalizationCompleted:
		return true

	default:
		return false
	}
}

// FailureClass describes a bounded diagnostic failure classification.
type FailureClass string

const (
	FailureNone         FailureClass = ""
	FailureTechnical    FailureClass = "technical"
	FailureCancellation FailureClass = "cancellation"
	FailureDeadline     FailureClass = "deadline"
	FailureProgress     FailureClass = "progress"
	FailureFinalization FailureClass = "finalization"
	FailureReporting    FailureClass = "reporting"
)

// Event describes an individual execution lifecycle observation.
// Execution results remain the canonical source of acceptance outcomes.
type Event struct {
	ExecutionID  string
	PlanID       string
	Sequence     uint64
	Kind         EventKind
	StepID       string
	ParentStepID string
	Title        string
	State        State
	Timestamp    time.Time
	Elapsed      time.Duration
	Observation  WaitObservation
	SkipReason   string
	Failure      FailureClass
}

// Validate checks an individual event without modifying execution state.
func (e Event) Validate() error {
	if !validIdentity(e.ExecutionID) {
		return invalidEvent("invalid execution identity")
	}

	if !validIdentity(e.PlanID) {
		return invalidEvent("invalid plan identity")
	}

	if e.Sequence == 0 {
		return invalidEvent("invalid sequence identity")
	}

	if !e.Kind.Valid() {
		return invalidEvent("unknown event kind")
	}

	if !validText(e.Title, maxTitleLength) {
		return invalidEvent("invalid event title")
	}

	if e.Timestamp.IsZero() || e.Elapsed < 0 {
		return invalidEvent("invalid event timing")
	}

	if !e.validSubject() {
		return invalidEvent("invalid event subject")
	}

	if !e.validState() {
		return invalidEvent("invalid event state")
	}

	if !e.validObservation() {
		return invalidEvent("invalid wait observation")
	}

	if !e.validSkip() {
		return invalidEvent("invalid skip information")
	}

	if !e.validFailure() {
		return invalidEvent("invalid failure classification")
	}

	switch e.Kind {
	case EventRunStarted,
		EventStepStarted,
		EventFinalizationStarted:
		if e.Elapsed != 0 {
			return invalidEvent("started event has elapsed duration")
		}
	}

	return nil
}

// validSubject validates the execution or step identity scope.
func (e Event) validSubject() bool {
	switch e.Kind {
	case EventStepStarted,
		EventStepWaiting,
		EventStepResumed,
		EventStepCompleted:
		if !validIdentity(e.StepID) {
			return false
		}

		if e.ParentStepID == "" {
			return true
		}

		return validIdentity(e.ParentStepID) &&
			e.ParentStepID != e.StepID

	default:
		return e.StepID == "" &&
			e.ParentStepID == ""
	}
}

// validState validates the event-specific lifecycle classification.
func (e Event) validState() bool {
	switch e.Kind {
	case EventRunStarted,
		EventStepStarted,
		EventStepResumed,
		EventFinalizationStarted:
		return e.State == StateRunning

	case EventStepWaiting:
		return e.State == StateWaiting

	case EventStepCompleted:
		return e.State.Terminal()

	case EventRunCompleted:
		return e.State == StatePassed ||
			e.State == StateFailed ||
			e.State == StateCancelled

	case EventFinalizationCompleted:
		return e.State == StatePassed ||
			e.State == StateFailed

	default:
		return false
	}
}

// validObservation accepts wait information only for waiting events.
// Descriptive observation deadlines do not establish execution deadlines.
func (e Event) validObservation() bool {
	if e.Kind == EventStepWaiting {
		return validText(e.Observation.Message, maxTitleLength)
	}

	return e.Observation.Message == "" &&
		e.Observation.Deadline.IsZero()
}

// validSkip preserves the timing and applicability result contract.
func (e Event) validSkip() bool {
	switch e.State {
	case StateSkipped:
		return e.Elapsed == 0 &&
			validText(e.SkipReason, maxReasonLength)

	case StateNotRun:
		return e.Elapsed == 0 &&
			e.SkipReason == ""

	default:
		return e.SkipReason == ""
	}
}

// validFailure accepts exclusively bounded failure classifications.
func (e Event) validFailure() bool {
	switch e.State {
	case StateFailed:
		switch e.Failure {
		case FailureTechnical,
			FailureDeadline,
			FailureProgress,
			FailureFinalization,
			FailureReporting:
			return true

		default:
			return false
		}

	case StateCancelled:
		return e.Failure == FailureCancellation

	default:
		return e.Failure == FailureNone
	}
}

// invalidEvent deliberately reports only controlled validation diagnostics,
// without reproducing untrusted event payloads.
func invalidEvent(reason string) error {
	return fmt.Errorf("%w: %s", ErrInvalidEvent, reason)
}
