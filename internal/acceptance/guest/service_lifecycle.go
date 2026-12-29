package guest

import (
	"context"
	"errors"
)

const guestServiceLifecycleCleanupTimeout = guestServiceControlTimeout +
	guestServiceObservationTimeout +
	2*guestServiceTerminationTimeout

var errGuestServiceLifecycle = errors.New(
	"managed guest service lifecycle failed",
)

type guestServiceLifecycleExecute func(
	context.Context,
	guestServiceOperation,
) (guestServiceState, error)

// guestServiceLifecycle tracks responsibility for the managed service.
//
// The handle is exclusively owned by one serialized acceptance
// orchestration. Ownership is claimed before a start attempt and
// released only after an independently validated clean stop.
type guestServiceLifecycle struct {
	execute guestServiceLifecycleExecute
	owned   bool
	closed  bool
}

// valid checks whether the handle may perform lifecycle operations.
func (service *guestServiceLifecycle) valid() bool {
	return service != nil &&
		service.execute != nil &&
		!service.closed
}

// runOperation preserves command failures and cancellation without
// publishing an observation from an unsuccessful operation.
func (service *guestServiceLifecycle) runOperation(
	ctx context.Context,
	operation guestServiceOperation,
) (guestServiceState, error) {
	if ctx == nil || !service.valid() {
		return guestServiceState{}, errGuestServiceLifecycle
	}

	if err := ctx.Err(); err != nil {
		return guestServiceState{}, errors.Join(
			errGuestServiceLifecycle,
			err,
		)
	}

	state, err := service.execute(ctx, operation)

	if status := ctx.Err(); err != nil || status != nil {
		return guestServiceState{}, errors.Join(
			errGuestServiceLifecycle,
			err,
			status,
		)
	}

	if operation != guestServiceShow &&
		state != (guestServiceState{}) {
		return guestServiceState{}, errGuestServiceLifecycle
	}

	return state, nil
}

// verifyStopped independently establishes the required clean state.
func (service *guestServiceLifecycle) verifyStopped(
	ctx context.Context,
) error {
	state, err := service.runOperation(ctx, guestServiceShow)
	if err != nil {
		return err
	}

	if err := validateGuestServiceStopped(state); err != nil {
		return errors.Join(errGuestServiceLifecycle, err)
	}

	return nil
}

// prepareGuestServiceWith validates the initial clean stopped state
// and obtains interactive authorization without claiming ownership.
func prepareGuestServiceWith(
	ctx context.Context,
	execute guestServiceLifecycleExecute,
) (*guestServiceLifecycle, error) {
	service := &guestServiceLifecycle{
		execute: execute,
	}

	if err := service.verifyStopped(ctx); err != nil {
		return nil, err
	}

	if err := service.Authorize(ctx); err != nil {
		return nil, err
	}

	return service, nil
}

// Authorize refreshes operator authorization without changing
// service ownership.
func (service *guestServiceLifecycle) Authorize(
	ctx context.Context,
) error {
	_, err := service.runOperation(ctx, guestServiceAuthorize)

	return err
}

// Start revalidates the stopped state before claiming ownership.
//
// A failed or cancelled start attempt retains responsibility for
// subsequent noninteractive cleanup.
func (service *guestServiceLifecycle) Start(
	ctx context.Context,
) error {
	if ctx == nil || !service.valid() || service.owned {
		return errGuestServiceLifecycle
	}

	if err := service.verifyStopped(ctx); err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return errors.Join(errGuestServiceLifecycle, err)
	}

	// A failed start command does not prove that the service
	// remained stopped. Claim responsibility before the attempt.
	service.owned = true

	_, err := service.runOperation(ctx, guestServiceStart)

	return err
}

// Stop stops an owned service and independently verifies its
// clean stopped state before releasing ownership.
func (service *guestServiceLifecycle) Stop(
	ctx context.Context,
) error {
	if ctx == nil || !service.valid() || !service.owned {
		return errGuestServiceLifecycle
	}

	if _, err := service.runOperation(ctx, guestServiceStop); err != nil {
		return err
	}

	if err := service.verifyStopped(ctx); err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return errors.Join(errGuestServiceLifecycle, err)
	}

	service.owned = false

	return nil
}

// Close performs bounded noninteractive cleanup independently
// of cancellation of the originating acceptance context.
//
// An unowned service is never stopped by cleanup. Successful cleanup
// finalizes the handle; failed cleanup retains ownership for retry.
func (service *guestServiceLifecycle) Close(
	ctx context.Context,
) error {
	if ctx == nil || service == nil || service.execute == nil {
		return errGuestServiceLifecycle
	}

	if service.closed {
		return nil
	}

	if service.owned {
		cleanup, cancel := context.WithTimeout(
			context.WithoutCancel(ctx),
			guestServiceLifecycleCleanupTimeout,
		)
		defer cancel()

		if err := service.Stop(cleanup); err != nil {
			return err
		}
	}

	service.closed = true

	return nil
}
