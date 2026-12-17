package session

import (
	"context"
	"errors"
	"sync"
	"time"
)

var (
	ErrCapacity             = errors.New("session capacity reached")
	ErrInvalidConfiguration = errors.New("invalid session configuration")
)

// Manager bounds the number and optionally the lifetime
// of active sessions.
type Manager struct {
	slots   chan struct{}
	timeout time.Duration
}

// New creates a session manager with explicit resource limits.
// A zero timeout disables the session lifetime limit.
// Parent context cancellation and deadlines remain effective.
func New(maxActive int, timeout time.Duration) (*Manager, error) {
	if maxActive <= 0 || timeout < 0 {
		return nil, ErrInvalidConfiguration
	}

	return &Manager{
		slots:   make(chan struct{}, maxActive),
		timeout: timeout,
	}, nil
}

// Acquire reserves a session slot without blocking.
// The returned release function must be called when the session ends.
func (m *Manager) Acquire(parent context.Context) (
	context.Context,
	func(),
	error,
) {
	if err := parent.Err(); err != nil {
		return nil, nil, err
	}

	select {
	case m.slots <- struct{}{}:
	default:
		return nil, nil, ErrCapacity
	}

	var ctx context.Context
	var cancel context.CancelFunc

	if m.timeout > 0 {
		ctx, cancel = context.WithTimeout(parent, m.timeout)
	} else {
		ctx, cancel = context.WithCancel(parent)
	}

	var once sync.Once

	release := func() {
		once.Do(func() {
			cancel()
			<-m.slots
		})
	}

	if err := ctx.Err(); err != nil {
		release()
		return nil, nil, err
	}

	return ctx, release, nil
}

// Active returns the current number of reserved session slots.
func (m *Manager) Active() int {
	return len(m.slots)
}

// Capacity returns the configured maximum session count.
func (m *Manager) Capacity() int {
	return cap(m.slots)
}
