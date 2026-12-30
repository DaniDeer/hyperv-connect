package guest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

var errGuestNativeGatewayRecovery = errors.New(
	"native guest gateway recovery observation failed",
)

type guestNativeGatewayRecoveryObserve func(
	context.Context,
	networkprobe.GatewayHTTPSettings,
) (networkprobe.GatewayHTTPObservation, error)

type guestNativeGatewayRecoveryWait func(
	context.Context,
	time.Duration,
) error

// guestNativeGatewayRecoverySettings binds independently
// validated guest and gateway addresses to the HTTP probe.
//
// The guest address is retained without masking its host bits.
func guestNativeGatewayRecoverySettings(
	network profile.GuestNetworkProfile,
) (networkprobe.GatewayHTTPSettings, bool) {
	settings := networkprobe.GatewayHTTPSettings{
		Source:  network.Address.Addr(),
		Gateway: network.Gateway.Address,
	}

	return settings, network.Address.IsValid() &&
		network.Address.Contains(network.Gateway.Address) &&
		settings.Valid()
}

// guestNativeGatewayRecoveryState translates only explicitly
// supported classifications. Unknown values remain invalid.
func guestNativeGatewayRecoveryState(
	observed networkprobe.GatewayHTTPObservation,
) guestGatewayRecoveryState {
	switch observed {
	case networkprobe.GatewayHTTPReachable:
		return guestGatewayRecoveryReachable

	case networkprobe.GatewayHTTPUnavailable:
		return guestGatewayRecoveryUnavailable

	default:
		return 0
	}
}

// bindGuestNativeGatewayRecoveryProbe delegates one observation
// without interpreting operational errors as negative observations.
//
// Attempt and overall deadline ownership remain with the qualified
// guest recovery observation coordinator.
func bindGuestNativeGatewayRecoveryProbe(
	settings networkprobe.GatewayHTTPSettings,
	observe guestNativeGatewayRecoveryObserve,
) guestGatewayRecoveryProbe {
	return func(
		ctx context.Context,
	) (guestGatewayRecoveryState, error) {
		observed, err := observe(ctx, settings)
		if err != nil {
			return 0, err
		}

		return guestNativeGatewayRecoveryState(observed), nil
	}
}

// verifyNativeGuestGatewayRecoveryInitial verifies one initial
// reachable observation under the caller's effective deadline.
func verifyNativeGuestGatewayRecoveryInitial(
	ctx context.Context,
	network profile.GuestNetworkProfile,
) error {
	return verifyNativeGuestGatewayRecoveryInitialWith(
		ctx,
		network,
		bindNativeGuestDHCPRecoveryObservation(network, networkprobe.GatewayHTTPReachable),
	)
}

func verifyNativeGuestGatewayRecoveryInitialWith(
	ctx context.Context,
	network profile.GuestNetworkProfile,
	observe guestNativeGatewayRecoveryObserve,
) error {
	settings, valid := guestNativeGatewayRecoverySettings(network)

	if ctx == nil || !valid || observe == nil {
		return errors.Join(
			errGuestNativeGatewayRecovery,
			errInvalidGuestGatewayRecoveryObservation,
		)
	}

	if _, ok := ctx.Deadline(); !ok {
		return errors.Join(
			errGuestNativeGatewayRecovery,
			errInvalidGuestGatewayRecoveryObservation,
		)
	}

	state, err := probeGuestGatewayRecoveryObservation(
		ctx,
		bindGuestNativeGatewayRecoveryProbe(settings, observe),
	)

	if status := guestGatewayRecoveryObservationStatus(
		ctx,
		"initial gateway observation",
		err,
	); status != nil {
		return errors.Join(
			errGuestNativeGatewayRecovery,
			status,
		)
	}

	switch state {
	case guestGatewayRecoveryReachable:
		return nil

	case guestGatewayRecoveryUnavailable:
		return fmt.Errorf(
			"%w: initial gateway HTTP unavailable",
			errGuestNativeGatewayRecovery,
		)

	default:
		// The qualified single-attempt coordinator returns the
		// zero state without an error only when discarding a
		// reachable observation after its attempt deadline.
		//
		// Initial verification must not retry or accept this
		// inconclusive observation.
		return errors.Join(
			errGuestNativeGatewayRecovery,
			context.DeadlineExceeded,
		)
	}
}

// waitForNativeGuestGatewayInterruption observes actual gateway
// unavailability rather than arbitrary probe execution failure.
func waitForNativeGuestGatewayInterruption(
	ctx context.Context,
	network profile.GuestNetworkProfile,
) error {
	return waitForNativeGuestGatewayRecoveryWith(
		ctx,
		network,
		networkprobe.GatewayHTTPUnavailable,
		bindNativeGuestDHCPRecoveryObservation(network, networkprobe.GatewayHTTPUnavailable),
		waitGuestGatewayRetry,
	)
}

// waitForNativeGuestGatewayRestoration observes restored
// canonical gateway HTTP connectivity.
func waitForNativeGuestGatewayRestoration(
	ctx context.Context,
	network profile.GuestNetworkProfile,
) error {
	return waitForNativeGuestGatewayRecoveryWith(
		ctx,
		network,
		networkprobe.GatewayHTTPReachable,
		bindNativeGuestDHCPRecoveryObservation(network, networkprobe.GatewayHTTPReachable),
		waitGuestGatewayRetry,
	)
}

func waitForNativeGuestGatewayRecoveryWith(
	ctx context.Context,
	network profile.GuestNetworkProfile,
	expected networkprobe.GatewayHTTPObservation,
	observe guestNativeGatewayRecoveryObserve,
	wait guestNativeGatewayRecoveryWait,
) error {
	settings, valid := guestNativeGatewayRecoverySettings(network)
	state := guestNativeGatewayRecoveryState(expected)

	if ctx == nil || !valid || !state.valid() ||
		observe == nil || wait == nil {
		return errors.Join(
			errGuestNativeGatewayRecovery,
			errInvalidGuestGatewayRecoveryObservation,
		)
	}

	if err := waitForGuestGatewayRecoveryWith(
		ctx,
		state,
		bindGuestNativeGatewayRecoveryProbe(settings, observe),
		guestGatewayRecoveryWait(wait),
	); err != nil {
		return errors.Join(errGuestNativeGatewayRecovery, err)
	}

	return nil
}
