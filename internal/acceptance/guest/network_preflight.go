package guest

import (
	"context"
	"errors"
	"runtime"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

var errGuestNetworkPreflightUnavailable = errors.New(
	"guest network preflight unavailable",
)

// guestNetworkPreflightOperations isolates native network
// observations from their deterministic composition.
type guestNetworkPreflightOperations struct {
	observeInterface func(
		context.Context,
		string,
	) (guestInterfaceObservation, error)

	observeRoutes func(
		context.Context,
	) ([]guestRouteObservation, error)
}

// guestNetworkPreflightStatus preserves operation failures
// and cancellation under the network preflight classification.
func guestNetworkPreflightStatus(
	ctx context.Context,
	operationErr error,
) error {
	status := ctx.Err()

	if operationErr == nil && status == nil {
		return nil
	}

	return errors.Join(
		errGuestNetworkPreflightUnavailable,
		operationErr,
		status,
	)
}

// validateGuestNetwork verifies the expected active guest
// network configuration without acquiring or modifying it.
//
// The caller supplies validated profile settings and invokes
// this operation when the declared network must be available.
func validateGuestNetwork(
	ctx context.Context,
	settings profile.GuestNetworkProfile,
) error {
	return validateGuestNetworkWith(
		ctx,
		settings,
		runtime.GOOS,
		guestNetworkPreflightOperations{
			observeInterface: observeGuestInterface,
			observeRoutes:    observeGuestRoutes,
		},
	)
}

// validateGuestNetworkWith composes the qualified native
// observations and deterministic validators in strict order.
//
// No subsequent operation may execute after a failed or
// cancelled prerequisite.
func validateGuestNetworkWith(
	ctx context.Context,
	settings profile.GuestNetworkProfile,
	platform string,
	ops guestNetworkPreflightOperations,
) error {
	if ctx == nil ||
		ops.observeInterface == nil ||
		ops.observeRoutes == nil {
		return errGuestNetworkPreflightUnavailable
	}

	if platform != "linux" {
		return guestNetworkPreflightStatus(
			ctx,
			errUnsupportedGuestPlatform,
		)
	}

	if err := guestNetworkPreflightStatus(ctx, nil); err != nil {
		return err
	}

	observedInterface, err := ops.observeInterface(
		ctx,
		settings.Interface,
	)
	if err != nil {
		err = errors.Join(
			errGuestInterfaceUnavailable,
			err,
		)
	}

	if err := guestNetworkPreflightStatus(ctx, err); err != nil {
		return err
	}

	if err := guestNetworkPreflightStatus(
		ctx,
		validateGuestInterface(settings, observedInterface),
	); err != nil {
		return err
	}

	observedRoutes, err := ops.observeRoutes(ctx)
	if err != nil {
		err = errors.Join(
			errGuestRouteObservationUnavailable,
			err,
		)
	}

	if err := guestNetworkPreflightStatus(ctx, err); err != nil {
		return err
	}

	return guestNetworkPreflightStatus(
		ctx,
		validateGuestRoute(settings, observedRoutes),
	)
}
