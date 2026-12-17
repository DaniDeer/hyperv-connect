package relay

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

var ErrIdleTimeout = errors.New("relay idle timeout")

// idleTracker tracks successful data transfer in both directions.
type idleTracker struct {
	mu           sync.Mutex
	lastActivity time.Time
}

func (t *idleTracker) touch() {
	t.mu.Lock()
	t.lastActivity = time.Now()
	t.mu.Unlock()
}

func (t *idleTracker) checkExpiration(
	timeout time.Duration,
	cancel context.CancelCauseFunc,
) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()

	remaining := timeout - time.Since(t.lastActivity)

	if remaining <= 0 {
		cancel(ErrIdleTimeout)
	}

	return remaining
}

// activityWriter records successfully transferred bytes.
type activityWriter struct {
	writer  io.Writer
	tracker *idleTracker
}

func (w activityWriter) Write(p []byte) (int, error) {
	n, err := w.writer.Write(p)

	if n > 0 {
		w.tracker.touch()
	}

	return n, err
}

// watchIdle cancels the relay when no data has been transferred
// in either direction for the configured idle timeout.
func watchIdle(
	ctx context.Context,
	timeout time.Duration,
	tracker *idleTracker,
	cancel context.CancelCauseFunc,
) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return

		case <-timer.C:
			remaining := tracker.checkExpiration(timeout, cancel)

			if remaining <= 0 {
				return
			}

			timer.Reset(remaining)
		}
	}
}
