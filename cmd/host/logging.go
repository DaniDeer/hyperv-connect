package main

import (
	"errors"
	"io"
	"log/slog"

	"github.com/DaniDeer/go-logx/logx"
)

var (
	errHostConfiguration = errors.New(
		"host configuration failed",
	)
	errHostLoggingAcquisition = errors.New(
		"host logging acquisition failed",
	)
	errHostLoggingCleanup = errors.New(
		"host logging cleanup failed",
	)
	errHostLoggingDiagnostics = errors.New(
		"historical logging failures observed",
	)
	errHostLoggingReport = errors.New(
		"independent logging diagnostic report failed",
	)
	errHostRuntimeShutdown = errors.New(
		"host runtime shutdown incomplete",
	)
)

// hostFailureReason returns a bounded diagnostic category.
//
// Underlying errors may contain configuration values,
// filesystem paths or sensitive networking information.
func hostFailureReason(err error) string {
	switch {
	case errors.Is(err, errHostRuntimeShutdown):
		return "runtime_shutdown_incomplete"

	case errors.Is(err, errHostLoggingAcquisition):
		return "logging_acquisition_failed"

	case errors.Is(err, errHostLoggingCleanup):
		return "logging_cleanup_failed"

	case errors.Is(err, errHostLoggingDiagnostics):
		return "logging_failures_observed"

	case errors.Is(err, errHostLoggingReport):
		return "logging_diagnostic_report_failed"

	case errors.Is(err, errHostConfiguration):
		return "configuration_failed"

	default:
		return "host_operation_failed"
	}
}

// finishHostLogging finalizes the host-owned logger after
// the host networking operation and its deferred cleanup
// have returned.
//
// Incomplete runtime shutdown does not establish that
// logging producers have stopped. That fatal path is
// reported independently by the process entry point.
func finishHostLogging(
	result *logx.Result,
	runErr error,
	diagnosticOutput io.Writer,
) error {
	if errors.Is(runErr, errHostRuntimeShutdown) {
		return runErr
	}

	if runErr != nil {
		result.Logger.Error(
			"host.failed",
			slog.String(
				"reason",
				hostFailureReason(runErr),
			),
		)
	} else {
		result.Logger.Info("host.stopped")
	}

	cleanupErr := result.Cleanup()

	report := newLoggingDiagnosticReport(
		result.Diagnostics.Snapshot(),
		cleanupErr != nil,
	)

	finalErr := runErr

	if cleanupErr != nil {
		finalErr = errors.Join(
			finalErr,
			errHostLoggingCleanup,
			cleanupErr,
		)
	}

	if report.hasObservedFailures() {
		finalErr = errors.Join(
			finalErr,
			errHostLoggingDiagnostics,
		)
	}

	if err := report.emit(diagnosticOutput); err != nil {
		finalErr = errors.Join(
			finalErr,
			errHostLoggingReport,
			err,
		)
	}

	return finalErr
}
