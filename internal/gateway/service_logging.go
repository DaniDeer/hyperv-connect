package gateway

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
)

// serviceLogger derives service-specific context without
// acquiring or owning additional logging resources.
func (r *Runtime) serviceLogger(
	service string,
	protocol string,
) *slog.Logger {
	return r.runtimeLogger().With(
		slog.String("component", "gateway.service"),
		slog.String("service.kind", service),
		slog.String("protocol", protocol),
	)
}

// logServiceTermination distinguishes expected service
// shutdown from unexpected service termination.
//
// Error details are deliberately excluded because they
// may contain sensitive transport or request information.
func logServiceTermination(
	logger *slog.Logger,
	stopping bool,
	err error,
) {
	if stopping {
		if err == nil ||
			errors.Is(err, context.Canceled) ||
			errors.Is(err, io.EOF) ||
			errors.Is(err, net.ErrClosed) ||
			errors.Is(err, http.ErrServerClosed) {
			logger.Info("service.stopped")
			return
		}

		logger.Warn(
			"service.shutdown.failed",
			slog.String("reason", "serve_failed"),
		)

		return
	}

	reason := "unexpected_exit"

	if err != nil {
		reason = "serve_failed"
	}

	logger.Error(
		"service.failed",
		slog.String("reason", reason),
	)
}
