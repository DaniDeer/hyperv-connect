package framework

import (
	"errors"
	"time"
)

// State identifies a generic acceptance lifecycle state.
type State string

const (
	StatePending   State = "pending"
	StateRunning   State = "running"
	StateWaiting   State = "waiting"
	StatePassed    State = "passed"
	StateFailed    State = "failed"
	StateCancelled State = "cancelled"
	StateSkipped   State = "skipped"
	StateNotRun    State = "not-run"
)

// Valid reports whether the state belongs to the lifecycle contract.
func (s State) Valid() bool {
	switch s {
	case StatePending,
		StateRunning,
		StateWaiting,
		StatePassed,
		StateFailed,
		StateCancelled,
		StateSkipped,
		StateNotRun:
		return true
	default:
		return false
	}
}

// Terminal reports whether the state represents a completed lifecycle.
func (s State) Terminal() bool {
	switch s {
	case StatePassed,
		StateFailed,
		StateCancelled,
		StateSkipped,
		StateNotRun:
		return true
	default:
		return false
	}
}

// CanTransitionTo reports whether the requested transition is allowed.
func (s State) CanTransitionTo(next State) bool {
	switch s {
	case StatePending:
		return next == StateRunning ||
			next == StateSkipped ||
			next == StateNotRun

	case StateRunning:
		return next == StateWaiting ||
			next == StatePassed ||
			next == StateFailed ||
			next == StateCancelled

	case StateWaiting:
		return next == StateRunning ||
			next == StateFailed ||
			next == StateCancelled

	default:
		return false
	}
}

// StepResult describes an operation or group outcome.
type StepResult struct {
	ID         string
	State      State
	Elapsed    time.Duration
	Err        error
	SkipReason string
	Children   []StepResult
}

// RunResult describes the outcome of an acceptance execution.
type RunResult struct {
	PlanID            string
	State             State
	Elapsed           time.Duration
	Steps             []StepResult
	ExecutionError    error
	ReporterError     error
	FinalizationError error
}

// Err combines execution, reporting, and finalization failures.
// The individually recorded error identities remain available.
func (r RunResult) Err() error {
	return errors.Join(
		r.ExecutionError,
		r.ReporterError,
		r.FinalizationError,
	)
}
