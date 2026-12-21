package lifecycle

import (
	"context"
	"errors"
	"sync"
)

var ErrStopping = errors.New("runtime is stopping")

// Runtime coordinates handler admission and cancellation
// for a single transport connection.
type Runtime struct {
	ctx    context.Context
	cancel context.CancelCauseFunc

	mu       sync.Mutex
	stopping bool
	active   int
	drained  chan struct{}
}

// New creates an independent transport runtime.
func New(parent context.Context) *Runtime {
	ctx, cancel := context.WithCancelCause(parent)

	return &Runtime{
		ctx:     ctx,
		cancel:  cancel,
		drained: make(chan struct{}),
	}
}

// Context returns the shared runtime context.
func (r *Runtime) Context() context.Context {
	return r.ctx
}

// Acquire admits a handler while the runtime is running.
//
// The returned release function must be called only after
// the handler has completed all associated resource cleanup.
func (r *Runtime) Acquire() (
	context.Context,
	func(),
	error,
) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.stopping {
		return nil, nil, ErrStopping
	}

	if err := r.ctx.Err(); err != nil {
		return nil, nil, err
	}

	r.active++

	var once sync.Once

	release := func() {
		once.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()

			r.active--

			if r.stopping && r.active == 0 {
				close(r.drained)
			}
		})
	}

	return r.ctx, release, nil
}

// Stop prevents new handler admission and cancels all
// contexts derived from this runtime.
//
// Stop does not wait for handler cleanup.
func (r *Runtime) Stop() {
	r.StopWithCause(nil)
}

// StopWithCause stops admission and cancels the runtime with
// the supplied cause. An existing cancellation cause is retained.
// A nil cause preserves normal Stop semantics.
func (r *Runtime) StopWithCause(cause error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.stopping {
		return
	}

	r.stopping = true
	r.cancel(cause)

	if r.active == 0 {
		close(r.drained)
	}
}

// Wait waits until the runtime has stopped and all admitted
// handlers have released their resources.
//
// The supplied context bounds the shutdown wait independently
// of the canceled runtime context.
func (r *Runtime) Wait(ctx context.Context) error {
	select {
	case <-r.drained:
		return nil
	default:
	}

	select {
	case <-r.drained:
		return nil

	case <-ctx.Done():
		return ctx.Err()
	}
}

// Active returns the number of admitted handlers that have
// not yet completed their lifecycle.
func (r *Runtime) Active() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.active
}
