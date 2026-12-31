package console

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/framework"
)

// Presentation limits match the qualified declarative plan contract.
const (
	maxTrackedSteps = 1024
	maxStepDepth    = 16
)

// ErrInvalidStream identifies inconsistent execution event streams.
var ErrInvalidStream = errors.New("invalid console event stream")

type stepPresentation struct {
	parent string
	title  string
	depth  int
	state  framework.State
}

// Reporter presents the lifecycle of one acceptance execution.
//
// Report calls must be serialized by the execution owner.
// The reporter does not own its output stream or start background workers.
type Reporter struct {
	output io.Writer

	executionID string
	planID      string
	planTitle   string
	sequence    uint64
	finished    bool

	steps       map[string]stepPresentation
	activeSteps int

	finalization      framework.State
	finalizationTitle string
}

// New constructs a console reporter without writing output.
func New(config Config) (*Reporter, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}

	return &Reporter{
		output: config.Output,
		steps:  make(map[string]stepPresentation),
	}, nil
}

// Report validates and observes an event before attempting its output.
//
// Accepted event identities remain consumed after output or context
// failures, allowing subsequent lifecycle observations to be delivered.
func (r *Reporter) Report(
	ctx context.Context,
	event framework.Event,
) error {
	if r == nil || r.output == nil || ctx == nil {
		return invalidStream("invalid reporter dependencies")
	}

	if err := event.Validate(); err != nil {
		return err
	}

	depth, err := r.observe(event)
	if err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	line := renderEvent(event, depth)

	written, err := io.WriteString(r.output, line)
	if err != nil {
		return err
	}

	if written != len(line) {
		return io.ErrShortWrite
	}

	return ctx.Err()
}

// observe establishes the execution-local presentation state.
// Invalid observations do not advance the stream.
func (r *Reporter) observe(event framework.Event) (int, error) {
	if r.sequence == 0 {
		return r.start(event)
	}

	if r.finished ||
		event.ExecutionID != r.executionID ||
		event.PlanID != r.planID ||
		r.sequence == ^uint64(0) ||
		event.Sequence != r.sequence+1 {
		return 0, invalidStream("inconsistent execution identity or sequence")
	}

	depth, err := r.observeLifecycle(event)
	if err != nil {
		return 0, err
	}

	r.sequence = event.Sequence

	return depth, nil
}

func (r *Reporter) start(event framework.Event) (int, error) {
	if event.Kind != framework.EventRunStarted ||
		event.Sequence != 1 {
		return 0, invalidStream("missing initial run event")
	}

	r.executionID = event.ExecutionID
	r.planID = event.PlanID
	r.planTitle = event.Title
	r.sequence = event.Sequence

	return 0, nil
}

func (r *Reporter) observeLifecycle(
	event framework.Event,
) (int, error) {
	switch event.Kind {
	case framework.EventRunStarted:
		return 0, invalidStream("duplicate run start")

	case framework.EventRunCompleted:
		return 0, r.completeRun(event)

	case framework.EventFinalizationStarted,
		framework.EventFinalizationCompleted:
		return 0, r.observeFinalization(event)

	default:
		if r.finalization != "" {
			return 0, invalidStream("step event after finalization started")
		}

		return r.observeStep(event)
	}
}

func (r *Reporter) completeRun(event framework.Event) error {
	if event.Title != r.planTitle ||
		r.activeSteps != 0 ||
		r.finalization == framework.StateRunning {
		return invalidStream("run completed with inconsistent active state")
	}

	r.finished = true

	return nil
}

func (r *Reporter) observeFinalization(
	event framework.Event,
) error {
	if r.activeSteps != 0 {
		return invalidStream("finalization with active steps")
	}

	switch event.Kind {
	case framework.EventFinalizationStarted:
		if r.finalization != "" {
			return invalidStream("duplicate finalization start")
		}

		r.finalization = framework.StateRunning
		r.finalizationTitle = event.Title

	case framework.EventFinalizationCompleted:
		if r.finalization != framework.StateRunning ||
			event.Title != r.finalizationTitle {
			return invalidStream("inconsistent finalization completion")
		}

		r.finalization = event.State
	}

	return nil
}

func (r *Reporter) observeStep(
	event framework.Event,
) (int, error) {
	step, exists := r.steps[event.StepID]

	if exists {
		return r.advanceStep(event, step)
	}

	return r.addStep(event)
}

func (r *Reporter) addStep(
	event framework.Event,
) (int, error) {
	if !validInitialStepEvent(event) {
		return 0, invalidStream("invalid initial step event")
	}

	if len(r.steps) >= maxTrackedSteps {
		return 0, invalidStream("step presentation limit exceeded")
	}

	depth, err := r.stepDepth(event)
	if err != nil {
		return 0, err
	}

	r.steps[event.StepID] = stepPresentation{
		parent: event.ParentStepID,
		title:  event.Title,
		depth:  depth,
		state:  event.State,
	}

	if event.State == framework.StateRunning {
		r.activeSteps++
	}

	return depth, nil
}

func validInitialStepEvent(event framework.Event) bool {
	return event.Kind == framework.EventStepStarted ||
		(event.Kind == framework.EventStepCompleted &&
			(event.State == framework.StateSkipped ||
				event.State == framework.StateNotRun))
}

func (r *Reporter) stepDepth(
	event framework.Event,
) (int, error) {
	if event.ParentStepID == "" {
		return 1, nil
	}

	parent, exists := r.steps[event.ParentStepID]
	if !exists {
		return 0, invalidStream("unknown parent step")
	}

	if parent.state != framework.StateRunning &&
		(parent.state != framework.StateNotRun ||
			event.State != framework.StateNotRun) {
		return 0, invalidStream("inactive parent step")
	}

	depth := parent.depth + 1

	if depth > maxStepDepth {
		return 0, invalidStream("step presentation depth exceeded")
	}

	return depth, nil
}

func (r *Reporter) advanceStep(
	event framework.Event,
	step stepPresentation,
) (int, error) {
	if event.ParentStepID != step.parent ||
		event.Title != step.title ||
		event.Kind == framework.EventStepStarted ||
		!step.state.CanTransitionTo(event.State) {
		return 0, invalidStream("inconsistent step transition")
	}

	if event.State.Terminal() {
		if r.hasActiveChildren(event.StepID) {
			return 0, invalidStream("step completed with active children")
		}

		r.activeSteps--
	}

	step.state = event.State
	r.steps[event.StepID] = step

	return step.depth, nil
}

func (r *Reporter) hasActiveChildren(parent string) bool {
	for _, step := range r.steps {
		if step.parent == parent && !step.state.Terminal() {
			return true
		}
	}

	return false
}

// invalidStream does not reproduce untrusted event payloads.
func invalidStream(reason string) error {
	return fmt.Errorf("%w: %s", ErrInvalidStream, reason)
}
