// Package dependencylog adapts external library diagnostics
// to the application-owned structured logging infrastructure.
package dependencylog

import (
	"context"
	"log/slog"
	"sync/atomic"

	"golang.org/x/time/rate"
)

const (
	diagnosticRate  = 5
	diagnosticBurst = 10
)

// reporter emits bounded diagnostic events without accepting
// external messages, errors, attributes or network identities.
//
// Each reporter owns an independent rate limit.
type reporter struct {
	logger     *slog.Logger
	limiter    *rate.Limiter
	suppressed atomic.Uint64
}

func newReporter(
	logger *slog.Logger,
	dependency string,
) *reporter {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	return &reporter{
		logger: logger.With(
			slog.String("dependency", dependency),
		),
		limiter: rate.NewLimiter(
			diagnosticRate,
			diagnosticBurst,
		),
	}
}

// report emits one sanitized diagnostic event.
//
// Disabled logging levels do not consume the rate limit.
// Suppression accounting describes rate-limited diagnostic
// events, not failed logging deliveries.
func (r *reporter) report(level slog.Level) {
	ctx := context.Background()

	if !r.logger.Enabled(ctx, level) {
		return
	}

	if !r.limiter.Allow() {
		r.suppressed.Add(1)
		return
	}

	r.logger.LogAttrs(
		ctx,
		level,
		"dependency.diagnostic",
		slog.Uint64(
			"suppressed_total",
			r.suppressed.Load(),
		),
	)
}
