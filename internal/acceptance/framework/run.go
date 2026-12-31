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

	// Reporter optionally receives structured execution events.
	Reporter Reporter

	// ReportingBudget bounds cooperative delivery of each event.
	ReportingBudget time.Duration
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
	return runWithEventSink(
		ctx,
		plan,
		config,
		clock,
		reporterSink(ctx, config),
	)
}

func runWithEventSink(
	ctx context.Context,
	plan Plan,
	config Config,
	clock executionClock,
	sink eventSink,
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

	if !validReporterConfig(config) {
		result.ExecutionError = ErrInvalidConfig

		return result
	}

	observer, err := newLifecycleObserver(
		plan,
		clock,
		sink,
	)
	if err != nil {
		result.ReporterError = err

		return result
	}

	started := clock.Now()

	observer.startRun(plan)

	result = executeObservedScenario(
		ctx,
		plan,
		executeObservedOperation,
		clock,
		config.FinalizationBudget,
		observer,
	)

	result.Elapsed = elapsedSince(clock, started)

	observer.completeRun(plan, &result)

	return result
}
