package framework

import (
	"context"
	"time"
)

// runWithFinalization owns the initiated scenario execution lifecycle.
// The finalization budget is supplied by the scenario owner.
func runWithFinalization(
	ctx context.Context,
	plan Plan,
	invoke operationExecutor,
	clock executionClock,
	finalizationBudget time.Duration,
) RunResult {
	result := RunResult{
		PlanID: plan.ID,
		State:  StateFailed,
	}

	if err := validateSequentialExecution(
		ctx, plan, invoke, clock,
	); err != nil {
		result.ExecutionError = err

		return result
	}

	if !validFinalizationBudget(plan, finalizationBudget) {
		result.ExecutionError = errInvalidExecution

		return result
	}

	return executeValidatedScenario(
		ctx,
		plan,
		invoke,
		clock,
		finalizationBudget,
	)
}

// executeValidatedScenario executes an already validated scenario.
// Its intermediate elapsed duration covers sequential execution only.
func executeValidatedScenario(
	ctx context.Context,
	plan Plan,
	invoke operationExecutor,
	clock executionClock,
	finalizationBudget time.Duration,
) RunResult {
	return executeObservedScenario(
		ctx,
		plan,
		withoutProgress(invoke),
		clock,
		finalizationBudget,
		nil,
	)
}

func executeObservedScenario(
	ctx context.Context,
	plan Plan,
	invoke observedOperationExecutor,
	clock executionClock,
	finalizationBudget time.Duration,
	observer *lifecycleObserver,
) RunResult {
	result := executeObservedSequence(
		ctx,
		plan,
		invoke,
		clock,
		observer,
	)

	if plan.Finalize == nil {
		return result
	}

	started := observer.startFinalization()

	// Preserve scenario context values without inheriting execution
	// cancellation or deadlines. The declared cleanup budget is independent.
	cleanup, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		finalizationBudget,
	)
	defer cancel()

	// Finalization failures remain independently identifiable.
	_, result.FinalizationError = completeOperation(
		cleanup,
		plan.Finalize(cleanup),
	)

	if result.FinalizationError != nil {
		result.State = StateFailed
	}

	observer.completeFinalization(
		started,
		result.FinalizationError,
	)

	return result
}

// validFinalizationBudget validates the scenario-owned cleanup budget.
func validFinalizationBudget(
	plan Plan,
	budget time.Duration,
) bool {
	return budget >= 0 &&
		(plan.Finalize == nil || budget > 0)
}
