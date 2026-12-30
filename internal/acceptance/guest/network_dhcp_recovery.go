package guest

import (
	"context"
	"errors"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func bindNativeGuestDHCPRecoveryObservation(
	network profile.GuestNetworkProfile,
	expected networkprobe.GatewayHTTPObservation,
) guestNativeGatewayRecoveryObserve {
	return bindGuestDHCPRecoveryObservation(
		network,
		expected,
		guestNetworkPreflightOperations{
			observeInterface: observeGuestInterface,
			observeRoutes:    observeGuestRoutes,
		},
		networkprobe.ObserveGatewayHTTP,
	)
}

// guestDHCPRecoverySourceAvailable distinguishes an absent
// source address from an invalid interface observation.
//
// During interruption, a source address with a different
// prefix still requires an independent HTTP observation.
// Restoration always requires the exact configured prefix.
func guestDHCPRecoverySourceAvailable(
	network profile.GuestNetworkProfile,
	observed guestInterfaceObservation,
	expected networkprobe.GatewayHTTPObservation,
) (bool, error) {
	err := validateGuestInterface(network, observed)

	if err == nil {
		return true, nil
	}

	if !errors.Is(err, errGuestAddressUnavailable) {
		return false, err
	}

	if expected == networkprobe.GatewayHTTPUnavailable {
		for _, address := range observed.addresses {
			if address.Addr() == network.Address.Addr() {
				return true, nil
			}
		}
	}

	return false, nil
}

// observeGuestDHCPRecoveryRoute requires the exact active
// default route without interpreting observation failures
// as missing DHCP configuration.
func observeGuestDHCPRecoveryRoute(
	ctx context.Context,
	network profile.GuestNetworkProfile,
	operations guestNetworkPreflightOperations,
) (bool, error) {
	if err := guestTransportRecoveryContextError(ctx); err != nil {
		return false, err
	}

	routes, err := operations.observeRoutes(ctx)

	if err != nil {
		err = errors.Join(errGuestRouteObservationUnavailable, err)
	}

	if status := errors.Join(
		err,
		guestTransportRecoveryContextError(ctx),
	); status != nil {
		return false, status
	}

	err = validateGuestRoute(network, routes)

	if status := guestTransportRecoveryContextError(ctx); status != nil {
		return false, errors.Join(err, status)
	}

	if errors.Is(err, errGuestDefaultRouteUnavailable) {
		return false, nil
	}

	return err == nil, err
}

// observeGuestDHCPRecoveryNetwork observes the source
// before any socket acquisition.
//
// A default route is required only for positive readiness.
// Its absence alone cannot establish gateway interruption.
func observeGuestDHCPRecoveryNetwork(
	ctx context.Context,
	network profile.GuestNetworkProfile,
	expected networkprobe.GatewayHTTPObservation,
	operations guestNetworkPreflightOperations,
) (bool, error) {
	if err := guestTransportRecoveryContextError(ctx); err != nil {
		return false, err
	}

	observed, err := operations.observeInterface(
		ctx,
		network.Interface,
	)

	if err != nil {
		err = errors.Join(errGuestInterfaceUnavailable, err)
	}

	if status := errors.Join(
		err,
		guestTransportRecoveryContextError(ctx),
	); status != nil {
		return false, status
	}

	available, err := guestDHCPRecoverySourceAvailable(
		network,
		observed,
		expected,
	)

	if status := guestTransportRecoveryContextError(ctx); status != nil {
		return false, errors.Join(err, status)
	}

	if err != nil ||
		!available ||
		expected == networkprobe.GatewayHTTPUnavailable {
		return available, err
	}

	return observeGuestDHCPRecoveryRoute(
		ctx, network, operations,
	)
}

// bindGuestDHCPRecoveryObservation composes independent
// DHCP observations with the qualified HTTP classifier.
//
// Socket errors are never translated into unavailability.
// The owning recovery coordinator retains all attempt and
// overall deadline semantics.
func bindGuestDHCPRecoveryObservation(
	network profile.GuestNetworkProfile,
	expected networkprobe.GatewayHTTPObservation,
	operations guestNetworkPreflightOperations,
	observe guestNativeGatewayRecoveryObserve,
) guestNativeGatewayRecoveryObserve {
	settings, valid := guestNativeGatewayRecoverySettings(network)

	if !valid ||
		network.Interface == "" ||
		!guestNativeGatewayRecoveryState(expected).valid() ||
		operations.observeInterface == nil ||
		observe == nil ||
		(expected == networkprobe.GatewayHTTPReachable &&
			operations.observeRoutes == nil) {
		return nil
	}

	return func(
		ctx context.Context,
		requested networkprobe.GatewayHTTPSettings,
	) (networkprobe.GatewayHTTPObservation, error) {
		if ctx == nil || requested != settings {
			return 0, errInvalidGuestGatewayRecoveryObservation
		}

		available, err := observeGuestDHCPRecoveryNetwork(
			ctx, network, expected, operations,
		)

		if err != nil {
			return 0, err
		}

		if err := guestTransportRecoveryContextError(ctx); err != nil {
			return 0, err
		}

		if !available {
			return networkprobe.GatewayHTTPUnavailable, nil
		}

		return observe(ctx, requested)
	}
}
