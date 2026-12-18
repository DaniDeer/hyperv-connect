package dependencylog

import (
	"log/slog"

	"github.com/go-logr/logr"
	"go.opentelemetry.io/otel"
)

// otelLogSink adapts OpenTelemetry's internal logr diagnostics
// without retaining external names, messages or attributes.
type otelLogSink struct {
	reporter *reporter
}

var _ logr.LogSink = (*otelLogSink)(nil)

func (*otelLogSink) Init(logr.RuntimeInfo) {}

// otelVerbosityLevel maps OpenTelemetry's documented verbosity
// levels to bounded structured logging severities.
func otelVerbosityLevel(level int) slog.Level {
	switch {
	case level <= 1:
		return slog.LevelWarn

	case level <= 4:
		return slog.LevelInfo

	default:
		return slog.LevelDebug
	}
}

func (s *otelLogSink) Enabled(level int) bool {
	return s.reporter.enabled(
		otelVerbosityLevel(level),
	)
}

func (s *otelLogSink) Info(
	level int,
	_ string,
	_ ...any,
) {
	s.reporter.report(
		otelVerbosityLevel(level),
	)
}

func (s *otelLogSink) Error(
	_ error,
	_ string,
	_ ...any,
) {
	s.reporter.report(slog.LevelError)
}

// WithValues deliberately discards untrusted external attributes.
func (s *otelLogSink) WithValues(_ ...any) logr.LogSink {
	return s
}

// WithName deliberately discards untrusted external logger names.
func (s *otelLogSink) WithName(_ string) logr.LogSink {
	return s
}

// otelErrorHandler reports OpenTelemetry handler failures without
// formatting or retaining external error values.
type otelErrorHandler struct {
	reporter *reporter
}

var _ otel.ErrorHandler = (*otelErrorHandler)(nil)

func (h *otelErrorHandler) Handle(err error) {
	if err != nil {
		h.reporter.report(slog.LevelError)
	}
}

// installTelemetryDiagnostics configures the process-owned
// OpenTelemetry diagnostic interfaces before provider activity.
//
// Internal logging and error handling receive independent
// diagnostic budgets.
func installTelemetryDiagnostics(logger *slog.Logger) func() {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	logReporter := newReporter(
		logger.With(
			slog.String("diagnostic.source", "internal_logger"),
		),
		"opentelemetry",
	)

	errorReporter := newReporter(
		logger.With(
			slog.String("diagnostic.source", "error_handler"),
		),
		"opentelemetry",
	)

	otel.SetLogger(logr.New(&otelLogSink{
		reporter: logReporter,
	}))

	otel.SetErrorHandler(&otelErrorHandler{
		reporter: errorReporter,
	})

	return func() {
		logReporter.stop()
		errorReporter.stop()
	}
}
