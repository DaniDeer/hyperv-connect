package guest

import (
	"context"
	"errors"
)

type guestServiceLifecycleResolve func(
	context.Context,
) (guestServiceExecutables, error)

type guestServiceLifecycleCommand func(
	context.Context,
	guestServiceOperation,
	guestServiceExecutables,
	guestServiceCommandStreams,
) (guestServiceState, error)

// prepareNativeGuestService composes qualified native executable
// resolution and command execution with the managed lifecycle.
//
// Preparation establishes a clean stopped service and operator
// authorization without claiming service ownership.
func prepareNativeGuestService(
	ctx context.Context,
	streams guestServiceCommandStreams,
) (*guestServiceLifecycle, error) {
	return prepareNativeGuestServiceWith(
		ctx,
		streams,
		resolveGuestServiceExecutables,
		runGuestServiceCommand,
	)
}

// prepareNativeGuestServiceWith binds independently supplied native
// operations to one exclusively owned lifecycle instance.
func prepareNativeGuestServiceWith(
	ctx context.Context,
	streams guestServiceCommandStreams,
	resolve guestServiceLifecycleResolve,
	execute guestServiceLifecycleCommand,
) (*guestServiceLifecycle, error) {
	if ctx == nil || resolve == nil || execute == nil {
		return nil, errGuestServiceLifecycle
	}

	if err := ctx.Err(); err != nil {
		return nil, errors.Join(errGuestServiceLifecycle, err)
	}

	// Preparation includes interactive authorization. All borrowed
	// operator files must be available before native resolution.
	if err := streams.validate(true); err != nil {
		return nil, errors.Join(
			errGuestServiceLifecycle,
			err,
			ctx.Err(),
		)
	}

	if err := ctx.Err(); err != nil {
		return nil, errors.Join(errGuestServiceLifecycle, err)
	}

	executables, err := resolve(ctx)

	if status := ctx.Err(); err != nil || status != nil {
		return nil, errors.Join(
			errGuestServiceLifecycle,
			err,
			status,
		)
	}

	if !executables.valid() {
		return nil, errors.Join(
			errGuestServiceLifecycle,
			errInvalidGuestServiceCommand,
		)
	}

	// Bind resolved paths and borrowed streams by value. Each
	// operation receives its own current execution context,
	// including independent lifecycle cleanup contexts.
	return prepareGuestServiceWith(
		ctx,
		func(
			execution context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			return execute(
				execution,
				operation,
				executables,
				streams,
			)
		},
	)
}
