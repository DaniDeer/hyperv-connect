package framework

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// eventSink receives an execution observation synchronously.
type eventSink func(Event) error

// eventPublisher owns the publication state of one execution.
// Publication calls must be serialized by the execution owner.
type eventPublisher struct {
	executionID string
	planID      string
	clock       executionClock
	sink        eventSink
	sequence    uint64
	finished    bool
	delivering  bool
}

// newExecutionID generates an execution-local correlation identity
// using 128 bits of cryptographic randomness.
func newExecutionID() (string, error) {
	var entropy [16]byte

	if _, err := rand.Read(entropy[:]); err != nil {
		return "", fmt.Errorf("generate execution identity: %w", err)
	}

	return "run-" + hex.EncodeToString(entropy[:]), nil
}

func newEventPublisher(
	executionID string,
	planID string,
	clock executionClock,
	sink eventSink,
) (*eventPublisher, error) {
	if !validIdentity(executionID) ||
		!validIdentity(planID) ||
		clock == nil ||
		sink == nil {
		return nil, invalidEvent("invalid event publisher dependencies")
	}

	return &eventPublisher{
		executionID: executionID,
		planID:      planID,
		clock:       clock,
		sink:        sink,
	}, nil
}

// publish completes and validates a lifecycle observation before delivery.
//
// A validated event consumes its sequence identity before sink invocation,
// including when the sink subsequently returns an error.
func (p *eventPublisher) publish(event Event) error {
	if p.delivering {
		return invalidEvent("reentrant event publication")
	}

	if p.finished {
		return invalidEvent("event stream already completed")
	}

	if event.ExecutionID != "" ||
		event.PlanID != "" ||
		event.Sequence != 0 ||
		!event.Timestamp.IsZero() {
		return invalidEvent("publisher-owned event fields supplied")
	}

	if !event.Kind.Valid() {
		return invalidEvent("unknown event kind")
	}

	if p.sequence == 0 && event.Kind != EventRunStarted {
		return invalidEvent("event stream has not started")
	}

	if p.sequence != 0 && event.Kind == EventRunStarted {
		return invalidEvent("event stream already started")
	}

	if p.sequence == ^uint64(0) {
		return invalidEvent("event sequence exhausted")
	}

	event.ExecutionID = p.executionID
	event.PlanID = p.planID
	event.Sequence = p.sequence + 1
	event.Timestamp = p.clock.Now()

	if err := event.Validate(); err != nil {
		return err
	}

	p.sequence = event.Sequence

	if event.Kind == EventRunCompleted {
		p.finished = true
	}

	p.delivering = true

	defer func() {
		p.delivering = false
	}()

	return p.sink(event)
}
