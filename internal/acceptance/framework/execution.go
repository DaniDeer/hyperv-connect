package framework

import (
	"context"
	"errors"
)

var errInvalidExecution = errors.New("invalid execution dependencies")

// operationExecutor is the internal leaf execution boundary.
type operationExecutor func(context.Context, Step) error

// observedOperationExecutor extends leaf execution with an optional
// execution-owned progress observation callback.
type observedOperationExecutor func(
	context.Context,
	Step,
	func(progressSnapshot),
) error

func withoutProgress(
	invoke operationExecutor,
) observedOperationExecutor {
	return func(
		ctx context.Context,
		step Step,
		_ func(progressSnapshot),
	) error {
		return invoke(ctx, step)
	}
}

// runSequential produces the intermediate sequential execution outcome.
// It does not own scenario finalization or reporting.
func runSequential(
	ctx context.Context,
	plan Plan,
	invoke operationExecutor,
) RunResult {
	return runSequentialWithClock(ctx, plan, invoke, systemClock{})
}

func runSequentialWithClock(
	ctx context.Context,
	plan Plan,
	invoke operationExecutor,
	clock executionClock,
) RunResult {
	if err := validateSequentialExecution(
		ctx, plan, invoke, clock,
	); err != nil {
		return RunResult{
			PlanID:         plan.ID,
			State:          StateFailed,
			ExecutionError: err,
		}
	}

	return executeValidatedSequence(ctx, plan, invoke, clock)
}

func validateSequentialExecution(
	ctx context.Context,
	plan Plan,
	invoke operationExecutor,
	clock executionClock,
) error {
	if err := plan.Validate(); err != nil {
		return err
	}

	if ctx == nil || invoke == nil || clock == nil {
		return errInvalidExecution
	}

	return nil
}

// executeValidatedSequence starts the sequential execution lifecycle.
// The complete plan and execution dependencies must already be validated.
func executeValidatedSequence(
	ctx context.Context,
	plan Plan,
	invoke operationExecutor,
	clock executionClock,
) RunResult {
	return executeObservedSequence(
		ctx,
		plan,
		withoutProgress(invoke),
		clock,
		nil,
	)
}

func executeObservedSequence(
	ctx context.Context,
	plan Plan,
	invoke observedOperationExecutor,
	clock executionClock,
	observer *lifecycleObserver,
) RunResult {
	result := RunResult{
		PlanID: plan.ID,
		State:  StateFailed,
	}

	started := clock.Now()

	result.Steps,
		result.State,
		result.ExecutionError = executeSequence(
		ctx,
		plan.Steps,
		invoke,
		clock,
		observer,
		"",
	)

	result.Elapsed = elapsedSince(clock, started)

	return result
}

func executeSequence(
	ctx context.Context,
	steps []Step,
	invoke observedOperationExecutor,
	clock executionClock,
	observer *lifecycleObserver,
	parent string,
) ([]StepResult, State, error) {
	results := make([]StepResult, 0, len(steps))

	state := StatePassed
	var failure error

	for _, step := range steps {
		if failure == nil {
			if err := executionContextError(ctx); err != nil {
				failure = err
				state = failureState(err)
			}
		}

		if failure != nil {
			results = append(
				results,
				notRunStep(step, observer, parent),
			)

			continue
		}

		result := executeStep(
			ctx,
			step,
			invoke,
			clock,
			observer,
			parent,
		)

		results = append(results, result)

		if result.State == StateFailed ||
			result.State == StateCancelled {
			failure = result.Err
			state = result.State
		}
	}

	if failure == nil {
		if err := executionContextError(ctx); err != nil {
			failure = err
			state = failureState(err)
		}
	}

	return results, state, failure
}

func executeStep(
	ctx context.Context,
	step Step,
	invoke observedOperationExecutor,
	clock executionClock,
	observer *lifecycleObserver,
	parent string,
) StepResult {
	result := StepResult{
		ID: step.ID,
	}

	if step.SkipReason != "" {
		result.State = StateSkipped
		result.SkipReason = step.SkipReason

		observer.completeStep(step, parent, result)

		return result
	}

	started := clock.Now()

	observer.startStep(step, parent)

	switch {
	case step.Children != nil:
		result.Children,
			result.State,
			result.Err = executeSequence(
			ctx,
			step.Children,
			invoke,
			clock,
			observer,
			step.ID,
		)

	default:
		observe := observer.observeProgress(
			step,
			parent,
			started,
		)

		result.State, result.Err = completeOperation(
			ctx,
			invoke(ctx, step, observe),
		)
	}

	result.Elapsed = elapsedSince(clock, started)

	observer.completeStep(step, parent, result)

	return result
}

func notRunStep(
	step Step,
	observer *lifecycleObserver,
	parent string,
) StepResult {
	result := StepResult{
		ID:    step.ID,
		State: StateNotRun,
	}

	// Unreached hierarchies are observed in declared preorder.
	observer.completeStep(step, parent, result)

	if len(step.Children) != 0 {
		result.Children = make(
			[]StepResult,
			0,
			len(step.Children),
		)

		for _, child := range step.Children {
			result.Children = append(
				result.Children,
				notRunStep(child, observer, step.ID),
			)
		}
	}

	return result
}

func executionContextError(ctx context.Context) error {
	err := ctx.Err()

	if err == nil {
		return nil
	}

	cause := context.Cause(ctx)

	if cause != nil && !errors.Is(err, cause) {
		return errors.Join(err, cause)
	}

	return err
}

func failureState(err error) State {
	if errors.Is(err, context.DeadlineExceeded) {
		return StateFailed
	}

	if errors.Is(err, context.Canceled) {
		return StateCancelled
	}

	return StateFailed
}

func completeOperation(
	ctx context.Context,
	operationError error,
) (State, error) {
	contextError := executionContextError(ctx)

	if operationError == nil {
		if contextError == nil {
			return StatePassed, nil
		}

		return failureState(contextError), contextError
	}

	if contextError == nil {
		return failureState(operationError), operationError
	}

	combined := errors.Join(operationError, contextError)

	if errors.Is(combined, context.DeadlineExceeded) {
		return StateFailed, combined
	}

	if errors.Is(operationError, context.Canceled) ||
		errors.Is(operationError, context.Cause(ctx)) {
		return failureState(contextError), combined
	}

	return StateFailed, combined
}
