package main

import (
	"errors"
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

	if err := result.Cleanup(); err != nil {
		return errors.Join(
			runErr,
			errHostLoggingCleanup,
			err,
		)
	}

	return runErr
}
