package main

import "log/slog"

// logRuntimeTransportEnd records a bounded transport termination
// category without serializing underlying network errors.
func logRuntimeTransportEnd(logger *slog.Logger, reason string) {
	switch reason {
	case "completed":
		logger.Info(
			"runtime.transport.ended",
			slog.String("outcome", "completed"),
			slog.String("reason", reason),
		)

	case "peer_eof", "shutdown_closed", "shutdown_cancelled":
		logger.Info(
			"runtime.transport.ended",
			slog.String("outcome", "interrupted"),
			slog.String("reason", reason),
		)

	case "setup_failed", "transport_error", "service_failed":
		logger.Error(
			"runtime.transport.ended",
			slog.String("outcome", "failed"),
			slog.String("reason", reason),
		)

	default:
		logger.Error(
			"runtime.transport.ended",
			slog.String("outcome", "failed"),
			slog.String("reason", "transport_error"),
		)
	}
}
