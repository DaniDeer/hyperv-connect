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
	result := executeValidatedSequence(
		ctx,
		plan,
		invoke,
		clock,
	)

	if plan.Finalize == nil {
		return result
	}

	// Preserve scenario context values without inheriting execution
	// cancellation or deadlines. The declared cleanup budget is independent.
	cleanup, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		finalizationBudget,
	)
	defer cancel()

	// Reuse the established context and error completion contract.
	// Finalization failures remain independently identifiable.
	_, result.FinalizationError = completeOperation(
		cleanup,
		plan.Finalize(cleanup),
	)

	if result.FinalizationError != nil {
		result.State = StateFailed
	}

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
