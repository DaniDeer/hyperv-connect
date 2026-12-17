package audit

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sync/atomic"

	"golang.org/x/time/rate"
)

// Logger provides rate-limited diagnostic logging without
// influencing authorization or admission decisions.
type Logger struct {
	limiter         *rate.Limiter
	structured      *slog.Logger
	suppressed      atomic.Uint64
	suppressedTotal atomic.Uint64
}

// NewStructured creates a rate-limited structured audit logger.
func NewStructured(
	eventsPerSecond float64,
	burst int,
	output *slog.Logger,
) (*Logger, error) {
	if math.IsNaN(eventsPerSecond) ||
		eventsPerSecond <= 0 ||
		eventsPerSecond > 1000 ||
		burst <= 0 ||
		output == nil {
		return nil, fmt.Errorf("invalid audit logger configuration")
	}

	return &Logger{
		limiter: rate.NewLimiter(
			rate.Limit(eventsPerSecond),
			burst,
		),
		structured: output,
	}, nil
}

// admit applies the shared rate limit and returns the
// pending suppression count for an admitted event.
func (l *Logger) admit() (uint64, bool) {
	if !l.limiter.Allow() {
		l.suppressedTotal.Add(1)
		l.suppressed.Add(1)
		return 0, false
	}

	return l.suppressed.Swap(0), true
}

// LogAttrs emits a structured event when capacity is available.
//
// The sink is synchronous. Rate limiting does not guarantee
// non-blocking output.
//
// The suppressed_events attribute is reserved for the logger.
func (l *Logger) LogAttrs(
	ctx context.Context,
	level slog.Level,
	event string,
	attrs ...slog.Attr,
) {
	if l.structured == nil ||
		!l.structured.Enabled(ctx, level) {
		return
	}

	suppressed, allowed := l.admit()
	if !allowed {
		return
	}

	// Do not modify the caller's attribute slice.
	if suppressed > 0 {
		updated := make([]slog.Attr, 0, len(attrs)+1)
		updated = append(updated, attrs...)
		updated = append(
			updated,
			slog.Uint64("suppressed_events", suppressed),
		)

		attrs = updated
	}

	l.structured.LogAttrs(ctx, level, event, attrs...)
}

// Suppressed returns the number of suppressed events
// not yet reported.
func (l *Logger) Suppressed() uint64 {
	return l.suppressed.Load()
}

// SuppressedTotal returns the cumulative number of
// suppressed events since logger initialization.
func (l *Logger) SuppressedTotal() uint64 {
	return l.suppressedTotal.Load()
}
