// Package dependencylog adapts external library diagnostics
// to the application-owned structured logging infrastructure.
package dependencylog

import (
	"context"
	"log/slog"
	"sync"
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
	mu      sync.RWMutex
	stopped bool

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
	r.reportCategory(level, "")
}

func (r *reporter) reportCategory(level slog.Level, category string) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if r.stopped {
		return
	}

	ctx := context.Background()

	if !r.logger.Enabled(ctx, level) {
		return
	}

	if !r.limiter.Allow() {
		r.suppressed.Add(1)
		return
	}

	attrs := []slog.Attr{slog.Uint64(
		"suppressed_total",
		r.suppressed.Load(),
	)}
	if category != "" {
		attrs = append(attrs, slog.String("diagnostic.category", category))
	}
	r.logger.LogAttrs(
		ctx,
		level,
		"dependency.diagnostic",
		attrs...,
	)
}

// stop disables future diagnostic delivery and waits for
// diagnostic calls already using the borrowed logger.
//
// Repeated and concurrent calls are safe.
func (r *reporter) stop() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.stopped = true
}

// enabled reports whether diagnostic delivery is currently
// enabled without consuming the reporter's rate limit.
func (r *reporter) enabled(level slog.Level) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return !r.stopped &&
		r.logger.Enabled(context.Background(), level)
}
