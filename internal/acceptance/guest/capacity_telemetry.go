package guest

import (
	"context"
	"errors"
	"time"
)

const guestCapacityTelemetryInterval = 12 * time.Second

var (
	errGuestCapacityTelemetry = errors.New(
		"guest capacity telemetry observation failed",
	)

	errGuestCapacityTelemetryHoldCompleted = errors.New(
		"recovery hold completed during capacity telemetry observation",
	)
)

// guestCapacityTelemetryWait observes bounded elapsed time
// alongside worker completion and parent cancellation.
type guestCapacityTelemetryWait func(
	context.Context,
	<-chan struct{},
	time.Duration,
) error

// guestCapacityTelemetryContextStatus also observes an elapsed
// effective deadline before asynchronous cancellation delivery.
func guestCapacityTelemetryContextStatus(
	ctx context.Context,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if deadline, ok := ctx.Deadline(); ok &&
		!time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}

	return nil
}

// guestCapacityTelemetryWaitStatus gives worker completion and
// context termination precedence over successful elapsed time.
func guestCapacityTelemetryWaitStatus(
	ctx context.Context,
	done <-chan struct{},
) error {
	contextErr := guestCapacityTelemetryContextStatus(ctx)

	select {
	case <-done:
		return errors.Join(
			errGuestCapacityTelemetryHoldCompleted,
			contextErr,
		)

	default:
		return contextErr
	}
}

// guestCapacityTelemetryObservationStatus preserves completed
// worker failures without releasing or cancelling the hold.
//
// Reading a completed worker result is safe only after its
// completion channel has been observed as closed.
func guestCapacityTelemetryObservationStatus(
	ctx context.Context,
	hold *guestRecoveryHold,
	operationErr error,
) error {
	status := guestCapacityTelemetryWaitStatus(
		ctx,
		hold.Done(),
	)

	if errors.Is(status, errGuestCapacityTelemetryHoldCompleted) {
		operationErr = errors.Join(
			operationErr,
			hold.wait(ctx),
		)
	}

	if status == nil && operationErr == nil {
		return nil
	}

	return errors.Join(
		errGuestCapacityTelemetry,
		status,
		operationErr,
	)
}

// waitGuestCapacityTelemetry waits for the specified observation
// interval without introducing another background worker.
//
// Worker completion and context termination prevent successful
// elapsed-time confirmation.
func waitGuestCapacityTelemetry(
	ctx context.Context,
	done <-chan struct{},
	interval time.Duration,
) error {
	if ctx == nil ||
		done == nil ||
		interval <= 0 ||
		interval > guestCapacityTelemetryInterval {
		return errGuestCapacityTelemetry
	}

	if err := guestCapacityTelemetryWaitStatus(
		ctx,
		done,
	); err != nil {
		return errors.Join(errGuestCapacityTelemetry, err)
	}

	timer := time.NewTimer(interval)
	defer timer.Stop()

	select {
	case <-timer.C:
	case <-ctx.Done():
	case <-done:
	}

	if err := guestCapacityTelemetryWaitStatus(
		ctx,
		done,
	); err != nil {
		return errors.Join(errGuestCapacityTelemetry, err)
	}

	return nil
}

// observeGuestCapacityTelemetry observes one complete native
// capacity telemetry interval while the recovery hold is active.
func observeGuestCapacityTelemetry(
	ctx context.Context,
	hold *guestRecoveryHold,
) error {
	return observeGuestCapacityTelemetryWith(
		ctx,
		hold,
		waitGuestCapacityTelemetry,
	)
}

// observeGuestCapacityTelemetryWith observes the qualified
// fixed interval without acquiring, releasing, or closing
// the caller's held flow resources.
func observeGuestCapacityTelemetryWith(
	ctx context.Context,
	hold *guestRecoveryHold,
	wait guestCapacityTelemetryWait,
) error {
	if ctx == nil || !hold.valid() || wait == nil {
		return errGuestCapacityTelemetry
	}

	if err := guestCapacityTelemetryObservationStatus(
		ctx,
		hold,
		nil,
	); err != nil {
		return err
	}

	if hold.releaseRequested {
		return errGuestCapacityTelemetry
	}

	err := wait(
		ctx,
		hold.Done(),
		guestCapacityTelemetryInterval,
	)

	return guestCapacityTelemetryObservationStatus(
		ctx,
		hold,
		err,
	)
}
