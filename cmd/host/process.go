package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

// runHostProcess owns the watchdog through host operation,
// final failure reporting and process termination.
//
// The production exit function does not return.
func runHostProcess(
	ctx context.Context,
	deadline time.Duration,
	run func(context.Context) error,
	stderr io.Writer,
	exit func(int),
) {
	stopWatchdog := watchHostShutdown(
		ctx,
		deadline,
		func() {
			exit(1)
		},
	)
	defer stopWatchdog()

	exit(reportHostExit(run(ctx), stderr))
}

// reportHostExit preserves the bounded diagnostic categories
// and established process exit codes.
func reportHostExit(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}

	reason := hostFailureReason(err)

	_, _ = fmt.Fprintln(
		stderr,
		"hyperv-connect:",
		reason,
	)

	if errors.Is(err, errHostLoggingCleanup) &&
		reason != "logging_cleanup_failed" {
		_, _ = fmt.Fprintln(
			stderr,
			"hyperv-connect: logging_cleanup_failed",
		)
	}

	if errors.Is(err, errHostLoggingReport) &&
		reason != "logging_diagnostic_report_failed" {
		_, _ = fmt.Fprintln(
			stderr,
			"hyperv-connect: logging_diagnostic_report_failed",
		)
	}

	if errors.Is(err, errHostCommandLine) {
		return 2
	}

	return 1
}
