package framework

import (
	"context"
	"errors"
	"time"
)

// ErrInvalidConfig identifies invalid framework execution configuration.
var ErrInvalidConfig = errors.New("invalid acceptance configuration")

// Config declares framework-owned execution settings.
// Its zero value is valid for scenarios without a finalizer.
type Config struct {
	// FinalizationBudget limits cooperative scenario finalization.
	// A declared finalizer requires a positive budget.
	FinalizationBudget time.Duration
}

// Run executes a declarative acceptance scenario synchronously.
// Its elapsed duration includes execution and scenario finalization.
func Run(
	ctx context.Context,
	plan Plan,
	config Config,
) RunResult {
	return runWithClock(ctx, plan, config, systemClock{})
}

// runWithClock establishes the complete timed scenario lifecycle.
// Validation precedes execution and resource finalization.
func runWithClock(
	ctx context.Context,
	plan Plan,
	config Config,
	clock executionClock,
) RunResult {
	result := RunResult{
		PlanID: plan.ID,
		State:  StateFailed,
	}

	if err := validateSequentialExecution(
		ctx,
		plan,
		executeOperation,
		clock,
	); err != nil {
		result.ExecutionError = err

		return result
	}

	if !validFinalizationBudget(
		plan,
		config.FinalizationBudget,
	) {
		result.ExecutionError = ErrInvalidConfig

		return result
	}

	started := clock.Now()

	result = executeValidatedScenario(
		ctx,
		plan,
		executeOperation,
		clock,
		config.FinalizationBudget,
	)

	result.Elapsed = elapsedSince(clock, started)

	return result
}
