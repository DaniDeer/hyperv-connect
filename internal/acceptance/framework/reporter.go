package framework

import "context"

// Reporter receives a structured execution event synchronously.
//
// Implementations must honor the supplied context and must not
// reenter the active execution's progress mutation methods.
//
// Reporter resources remain owned by the caller.
type Reporter func(context.Context, Event) error

func validReporterConfig(config Config) bool {
	if config.Reporter == nil {
		return config.ReportingBudget == 0
	}

	return config.ReportingBudget > 0
}

// reporterSink adapts the public reporter contract to the internal
// event publication boundary without introducing asynchronous delivery.
func reporterSink(
	ctx context.Context,
	config Config,
) eventSink {
	if config.Reporter == nil {
		return nil
	}

	return func(event Event) error {
		parent := reporterContextParent(ctx, event.Kind)

		reportContext, cancel := context.WithTimeout(
			parent,
			config.ReportingBudget,
		)
		defer cancel()

		// Preserve returned errors and detect cooperative context
		// failures even when a reporter returns nil.
		_, err := completeOperation(
			reportContext,
			config.Reporter(reportContext, event),
		)

		return err
	}
}

// reporterContextParent preserves active execution cancellation while
// allowing independently bounded lifecycle completion reporting.
func reporterContextParent(
	ctx context.Context,
	kind EventKind,
) context.Context {
	switch kind {
	case EventStepStarted,
		EventStepWaiting,
		EventStepResumed:
		return ctx

	default:
		return context.WithoutCancel(ctx)
	}
}
