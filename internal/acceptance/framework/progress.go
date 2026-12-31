package framework

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// ErrInvalidProgress identifies a violation of the operation progress contract.
var ErrInvalidProgress = errors.New("invalid operation progress")

// ErrProgressClosed identifies an observation submitted after operation completion.
var ErrProgressClosed = errors.New("operation progress closed")

type progressSnapshot struct {
	State       State
	Observation WaitObservation
	Closed      bool
}

// operationProgress owns the active lifecycle of exactly one operation.
// Its observations never change the underlying execution deadline.
type operationProgress struct {
	delivery    sync.Mutex
	mu          sync.Mutex
	ctx         context.Context
	state       State
	observation WaitObservation
	closed      bool
	violation   error
	observe     func(progressSnapshot)
}

func newOperationProgress(ctx context.Context) *operationProgress {
	return &operationProgress{
		ctx:   ctx,
		state: StateRunning,
	}
}

func (p *operationProgress) Wait(observation WaitObservation) error {
	p.delivery.Lock()
	defer p.delivery.Unlock()

	if err := p.wait(observation); err != nil {
		return err
	}

	if p.observe != nil {
		p.observe(p.snapshot())
	}

	return nil
}

func (p *operationProgress) wait(observation WaitObservation) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return ErrProgressClosed
	}

	if err := executionContextError(p.ctx); err != nil {
		return err
	}

	if !p.state.CanTransitionTo(StateWaiting) {
		return p.recordViolation("operation is not running")
	}

	if !validText(observation.Message, maxTitleLength) {
		return p.recordViolation("invalid wait observation message")
	}

	p.state = StateWaiting
	p.observation = observation

	return nil
}

func (p *operationProgress) Resume() error {
	p.delivery.Lock()
	defer p.delivery.Unlock()

	if err := p.resume(); err != nil {
		return err
	}

	if p.observe != nil {
		p.observe(p.snapshot())
	}

	return nil
}

func (p *operationProgress) resume() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return ErrProgressClosed
	}

	if err := executionContextError(p.ctx); err != nil {
		return err
	}

	if p.state != StateWaiting {
		return p.recordViolation("operation is not waiting")
	}

	p.state = StateRunning
	p.observation = WaitObservation{}

	return nil
}

// recordViolation retains the first contract violation without accumulating
// an unbounded error history. The caller must hold the progress mutex.
func (p *operationProgress) recordViolation(reason string) error {
	err := fmt.Errorf("%w: %s", ErrInvalidProgress, reason)

	if p.violation == nil {
		p.violation = err
	}

	return err
}

func (p *operationProgress) snapshot() progressSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()

	return progressSnapshot{
		State:       p.state,
		Observation: p.observation,
		Closed:      p.closed,
	}
}

// finish closes the observation capability while preserving technical errors.
// A failed or cancelled operation does not need to resume before returning.
func (p *operationProgress) finish(operationError error) error {
	// Drain any active observation before closing progress.
	p.delivery.Lock()
	defer p.delivery.Unlock()

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return ErrProgressClosed
	}

	if operationError == nil &&
		p.ctx.Err() == nil &&
		p.state == StateWaiting {
		_ = p.recordViolation("operation completed without resuming")
	}

	p.closed = true
	p.observation = WaitObservation{}
	p.observe = nil

	if p.violation == nil {
		return operationError
	}

	if operationError == nil {
		return p.violation
	}

	return errors.Join(operationError, p.violation)
}

// executeOperation supplies an independently owned progress capability
// without changing the technical operation or its execution context.
func executeOperation(ctx context.Context, step Step) error {
	return executeObservedOperation(ctx, step, nil)
}

func executeObservedOperation(
	ctx context.Context,
	step Step,
	observe func(progressSnapshot),
) (result error) {
	if ctx == nil || step.Operation == nil {
		return errInvalidExecution
	}

	if err := executionContextError(ctx); err != nil {
		return err
	}

	progress := newOperationProgress(ctx)
	progress.observe = observe

	defer func() {
		result = progress.finish(result)
	}()

	return step.Operation(ctx, progress)
}
