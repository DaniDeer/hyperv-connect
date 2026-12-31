package framework

import (
	"context"
	"errors"
	"time"
)

// lifecycleObserver owns execution-scoped lifecycle observations.
//
// The execution owner serializes publication, including operation
// progress transitions and their completion boundary.
type lifecycleObserver struct {
	publisher *eventPublisher
	err       error
}

func newLifecycleObserver(
	plan Plan,
	clock executionClock,
	sink eventSink,
) (*lifecycleObserver, error) {
	if sink == nil {
		return nil, nil
	}

	identity, err := newExecutionID()
	if err != nil {
		return nil, err
	}

	publisher, err := newEventPublisher(
		identity,
		plan.ID,
		clock,
		sink,
	)
	if err != nil {
		return nil, err
	}

	return &lifecycleObserver{
		publisher: publisher,
	}, nil
}

// publish preserves the first reporting failure without accumulating
// an unbounded error history or interrupting technical execution.
func (o *lifecycleObserver) publish(event Event) {
	if o == nil {
		return
	}

	if err := o.publisher.publish(event); err != nil && o.err == nil {
		o.err = err
	}
}

func (o *lifecycleObserver) startRun(plan Plan) {
	o.publish(Event{
		Kind:  EventRunStarted,
		Title: plan.Title,
		State: StateRunning,
	})
}

func (o *lifecycleObserver) completeRun(
	plan Plan,
	result *RunResult,
) {
	if o == nil {
		return
	}

	o.applyReportingFailure(result)

	o.publish(Event{
		Kind:    EventRunCompleted,
		Title:   plan.Title,
		State:   result.State,
		Elapsed: result.Elapsed,
		Failure: runFailureClass(*result),
	})

	// A terminal delivery failure still affects the canonical result.
	// An already submitted terminal event must never be repeated.
	o.applyReportingFailure(result)
}

func (o *lifecycleObserver) applyReportingFailure(result *RunResult) {
	if o.err != nil {
		result.ReporterError = o.err
		result.State = StateFailed
	}
}

func (o *lifecycleObserver) startStep(
	step Step,
	parent string,
) {
	o.publish(Event{
		Kind:         EventStepStarted,
		StepID:       step.ID,
		ParentStepID: parent,
		Title:        step.Title,
		State:        StateRunning,
	})
}

func (o *lifecycleObserver) completeStep(
	step Step,
	parent string,
	result StepResult,
) {
	o.publish(Event{
		Kind:         EventStepCompleted,
		StepID:       step.ID,
		ParentStepID: parent,
		Title:        step.Title,
		State:        result.State,
		Elapsed:      result.Elapsed,
		SkipReason:   result.SkipReason,
		Failure:      executionFailureClass(result.State, result.Err),
	})
}

func (o *lifecycleObserver) observeProgress(
	step Step,
	parent string,
	started time.Time,
) func(progressSnapshot) {
	if o == nil {
		return nil
	}

	return func(snapshot progressSnapshot) {
		kind := EventStepResumed

		if snapshot.State == StateWaiting {
			kind = EventStepWaiting
		}

		o.publish(Event{
			Kind:         kind,
			StepID:       step.ID,
			ParentStepID: parent,
			Title:        step.Title,
			State:        snapshot.State,
			Elapsed:      elapsedSince(o.publisher.clock, started),
			Observation:  snapshot.Observation,
		})
	}
}

func (o *lifecycleObserver) startFinalization() time.Time {
	if o == nil {
		return time.Time{}
	}

	started := o.publisher.clock.Now()

	o.publish(Event{
		Kind:  EventFinalizationStarted,
		Title: "Finalize scenario",
		State: StateRunning,
	})

	return started
}

func (o *lifecycleObserver) completeFinalization(
	started time.Time,
	err error,
) {
	if o == nil {
		return
	}

	state := StatePassed

	if err != nil {
		state = StateFailed
	}

	o.publish(Event{
		Kind:    EventFinalizationCompleted,
		Title:   "Finalize scenario",
		State:   state,
		Elapsed: elapsedSince(o.publisher.clock, started),
		Failure: finalizationFailureClass(err),
	})
}

func executionFailureClass(state State, err error) FailureClass {
	switch state {
	case StateCancelled:
		return FailureCancellation

	case StateFailed:
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return FailureDeadline

		case errors.Is(err, ErrInvalidProgress):
			return FailureProgress

		default:
			return FailureTechnical
		}

	default:
		return FailureNone
	}
}

func finalizationFailureClass(err error) FailureClass {
	switch {
	case err == nil:
		return FailureNone

	case errors.Is(err, context.DeadlineExceeded):
		return FailureDeadline

	default:
		return FailureFinalization
	}
}

func runFailureClass(result RunResult) FailureClass {
	switch {
	case result.FinalizationError != nil:
		return finalizationFailureClass(result.FinalizationError)

	case result.ReporterError != nil:
		return FailureReporting

	default:
		return executionFailureClass(
			result.State,
			result.ExecutionError,
		)
	}
}
