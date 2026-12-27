package host

import (
	"context"
	"errors"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

const (
	hostControlledExitTimeout = 60 * time.Second
	hostCleanupGraceTimeout   = 10 * time.Second
	hostCleanupForcedTimeout  = 5 * time.Second
)

var (
	errHostTerminationUnavailable = errors.New(
		"host termination: owned process unavailable",
	)

	errHostTerminationAlreadyRequested = errors.New(
		"host termination: interrupt already attempted",
	)

	errHostTerminationProcessExited = errors.New(
		"host termination: process already exited",
	)

	errHostTerminationNotRequested = errors.New(
		"host termination: cooperative interrupt not established",
	)

	errHostTerminationUnsuccessfulExit = errors.New(
		"host termination: unsuccessful process exit",
	)

	errHostTerminationUnobservedExit = errors.New(
		"host termination: process exit not observed",
	)

	errHostTerminationCleanupStarted = errors.New(
		"host termination: cleanup already initiated",
	)

	errHostCleanupIncomplete = errors.New(
		"host termination: process cleanup incomplete",
	)
)

// hostTerminationOperations binds termination to the acquired process.
type hostTerminationOperations struct {
	done      <-chan struct{}
	interrupt func() error
	wait      func(context.Context) (process.ExitResult, error)
	kill      func() error
}

func (o hostTerminationOperations) valid() bool {
	return o.done != nil &&
		o.interrupt != nil &&
		o.wait != nil &&
		o.kill != nil
}

// hostTermination owns serialized termination coordination.
//
// The caller retains ownership of acceptance state transitions.
// An interrupt attempt is recorded before invoking the native operation
// so cleanup cannot unintentionally deliver a second interrupt.
//
// Once cleanup starts, the controlled termination path is permanently
// unavailable for this coordinator.
type hostTermination struct {
	operations         hostTerminationOperations
	interruptAttempted bool
	interruptRequested bool
	cleanupStarted     bool
}

// newHostTermination binds coordination to a qualified owned process.
func newHostTermination(
	owned *hostProcess,
) (*hostTermination, error) {
	if owned == nil ||
		owned.process == nil ||
		owned.console == nil ||
		owned.process.PID() <= 0 {
		return nil, errHostTerminationUnavailable
	}

	return newHostTerminationWith(hostTerminationOperations{
		done:      owned.process.Done(),
		interrupt: owned.process.RequestInterrupt,
		wait:      owned.wait,
		kill:      owned.process.Kill,
	})
}

// newHostTerminationWith binds independently testable operations.
func newHostTerminationWith(
	operations hostTerminationOperations,
) (*hostTermination, error) {
	if !operations.valid() {
		return nil, errHostTerminationUnavailable
	}

	return &hostTermination{
		operations: operations,
	}, nil
}

func (t *hostTermination) valid() bool {
	return t != nil && t.operations.valid()
}

func (t *hostTermination) exited() bool {
	select {
	case <-t.operations.done:
		return true
	default:
		return false
	}
}

// request requests cooperative shutdown exactly once.
func (t *hostTermination) request(ctx context.Context) error {
	if !t.valid() || ctx == nil {
		return errHostTerminationUnavailable
	}

	if t.cleanupStarted {
		return errHostTerminationCleanupStarted
	}

	if t.interruptAttempted {
		return errHostTerminationAlreadyRequested
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if t.exited() {
		return errHostTerminationProcessExited
	}

	t.interruptAttempted = true

	if err := t.operations.interrupt(); err != nil {
		return errors.Join(err, ctx.Err())
	}

	t.interruptRequested = true

	return ctx.Err()
}

// waitForExit qualifies actual successful process termination.
//
// The operation never requests forced termination.
func (t *hostTermination) waitForExit(
	ctx context.Context,
) (process.ExitResult, error) {
	if !t.valid() || ctx == nil {
		return process.ExitResult{}, errHostTerminationUnavailable
	}

	if t.cleanupStarted {
		return process.ExitResult{}, errHostTerminationCleanupStarted
	}

	if !t.interruptRequested {
		return process.ExitResult{}, errHostTerminationNotRequested
	}

	waitContext, cancel := context.WithTimeout(
		ctx,
		hostControlledExitTimeout,
	)
	defer cancel()

	if err := waitContext.Err(); err != nil {
		return process.ExitResult{}, err
	}

	result, err := t.operations.wait(waitContext)

	if err != nil {
		return process.ExitResult{}, errors.Join(
			err,
			waitContext.Err(),
		)
	}

	if err := waitContext.Err(); err != nil {
		return process.ExitResult{}, err
	}

	if !t.exited() {
		return process.ExitResult{}, errHostTerminationUnobservedExit
	}

	if !result.Successful || result.Code != 0 {
		return process.ExitResult{}, errHostTerminationUnsuccessfulExit
	}

	return result, nil
}

// cleanup observes and, when necessary, terminates the owned process.
//
// Cleanup has independent deadlines and does not inherit cancellation
// from the failed acceptance operation.
//
// Unsuccessful exit codes are permitted during cleanup, but actual exit
// observation and resource release remain mandatory.
//
// Cleanup failures are returned separately from the acceptance failure.
func (t *hostTermination) cleanup() error {
	if !t.valid() {
		return errHostTerminationUnavailable
	}

	t.cleanupStarted = true

	var cleanupErr error

	if !t.exited() && !t.interruptAttempted {
		t.interruptAttempted = true

		if err := t.operations.interrupt(); err != nil {
			cleanupErr = errors.Join(cleanupErr, err)
		}
	}

	completed, graceErr := t.observeCleanupExit(
		hostCleanupGraceTimeout,
	)

	if completed {
		return errors.Join(cleanupErr, graceErr)
	}

	// Expiration of the cooperative cleanup period authorizes
	// escalation. It is not itself a failed final cleanup.
	if graceErr != nil && !errors.Is(graceErr, context.DeadlineExceeded) {
		cleanupErr = errors.Join(cleanupErr, graceErr)
	}

	if !t.exited() {
		if err := t.operations.kill(); err != nil {
			cleanupErr = errors.Join(cleanupErr, err)
		}
	}

	completed, forcedErr := t.observeCleanupExit(
		hostCleanupForcedTimeout,
	)

	if !completed {
		return errors.Join(
			cleanupErr,
			errHostCleanupIncomplete,
			forcedErr,
		)
	}

	return errors.Join(cleanupErr, forcedErr)
}

// observeCleanupExit independently observes process completion and
// releases associated console evidence resources.
//
// A process completing concurrently with deadline expiration is
// observed again through the same owned wait operation.
func (t *hostTermination) observeCleanupExit(
	timeout time.Duration,
) (bool, error) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		timeout,
	)
	defer cancel()

	_, err := t.operations.wait(ctx)

	if t.exited() {
		if errors.Is(err, context.DeadlineExceeded) ||
			errors.Is(err, context.Canceled) {
			_, err = t.operations.wait(ctx)
		}

		return true, err
	}

	if err != nil {
		return false, err
	}

	return false, errHostTerminationUnobservedExit
}
