package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/DaniDeer/go-logx/logx"
	"github.com/DaniDeer/hyperv-connect/internal/gateway"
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
	errHostRuntimeTelemetryShutdown = errors.New(
		"host runtime telemetry shutdown failed",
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

	case errors.Is(err, errHostRuntimeTelemetryShutdown):
		return "runtime_telemetry_shutdown_failed"

	case errors.Is(err, errHostShutdownRequestTimeout):
		return "shutdown_request_logging_timeout"

	case errors.Is(err, errHostLoggingAcquisition):
		return "logging_acquisition_failed"

	case errors.Is(err, errHostLoggingCleanup):
		return "logging_cleanup_failed"

	case errors.Is(err, errHostLoggingDiagnostics):
		return "logging_failures_observed"

	case errors.Is(err, errHostLoggingReport):
		return "logging_diagnostic_report_failed"

	case errors.Is(err, errHostCommandLine):
		return "invalid_command_line"

	case errors.Is(err, errHostConfiguration):
		return "configuration_failed"

	default:
		return "host_operation_failed"
	}
}

// classifyRuntimeShutdownError distinguishes incomplete network
// shutdown from telemetry cleanup failure after network shutdown.
func classifyRuntimeShutdownError(err error) error {
	if err == nil {
		return nil
	}

	if errors.Is(err, gateway.ErrRuntimeTelemetryShutdown) {
		return fmt.Errorf(
			"%w: %w",
			errHostRuntimeTelemetryShutdown,
			err,
		)
	}

	return fmt.Errorf(
		"%w: %w",
		errHostRuntimeShutdown,
		err,
	)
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
