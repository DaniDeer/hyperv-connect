package guest

import (
	"context"
	"errors"
	"runtime"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

// validateGuestDormantNetwork observes the persistent interface
// before service ownership and DHCP acquisition.
//
// Neither a DHCP address nor a default route is required while
// the managed transport is stopped.
func validateGuestDormantNetwork(
	ctx context.Context,
	settings profile.GuestNetworkProfile,
) error {
	return validateGuestDormantNetworkWith(
		ctx,
		settings,
		runtime.GOOS,
		guestNetworkPreflightOperations{
			observeInterface: observeGuestInterface,
		},
	)
}

func validateGuestDormantNetworkWith(
	ctx context.Context,
	settings profile.GuestNetworkProfile,
	platform string,
	operations guestNetworkPreflightOperations,
) error {
	if ctx == nil || operations.observeInterface == nil {
		return errGuestNetworkPreflightUnavailable
	}

	if platform != "linux" {
		return errors.Join(
			errGuestNetworkPreflightUnavailable,
			errUnsupportedGuestPlatform,
		)
	}

	if err := guestGatewayReadinessStatus(ctx); err != nil {
		return errors.Join(errGuestNetworkPreflightUnavailable, err)
	}

	gateway := networkprobe.GatewayHTTPSettings{
		Source:  settings.Address.Addr(),
		Gateway: settings.Gateway.Address,
	}

	if settings.Interface == "" ||
		!settings.Address.IsValid() ||
		!settings.Address.Contains(settings.Gateway.Address) ||
		!gateway.Valid() {
		return errors.Join(
			errGuestNetworkPreflightUnavailable,
			errInvalidGuestInterfaceSettings,
		)
	}

	observed, err := operations.observeInterface(
		ctx,
		settings.Interface,
	)

	if err != nil {
		err = errors.Join(errGuestInterfaceUnavailable, err)
	}

	if status := guestGatewayReadinessStatus(ctx); err != nil || status != nil {
		return errors.Join(
			errGuestNetworkPreflightUnavailable,
			err,
			status,
		)
	}

	if observed.name != settings.Interface || observed.index <= 0 {
		return errors.Join(
			errGuestNetworkPreflightUnavailable,
			errGuestInterfaceUnavailable,
		)
	}

	for _, address := range observed.addresses {
		if !address.IsValid() {
			return errors.Join(
				errGuestNetworkPreflightUnavailable,
				errGuestInterfaceUnavailable,
			)
		}
	}

	if err := guestGatewayReadinessStatus(ctx); err != nil {
		return errors.Join(errGuestNetworkPreflightUnavailable, err)
	}

	return nil
}

// bindGuestDHCPGatewayProbe requires the expected active network
// configuration before executing a source-bound gateway probe.
//
// The caller's existing readiness attempt context bounds both
// observations. A missing DHCP address or route is retried by
// the owning gateway readiness loop, without renewing its deadline.
func bindGuestDHCPGatewayProbe(
	network profile.GuestNetworkProfile,
	validate func(context.Context, profile.GuestNetworkProfile) error,
	probe guestGatewayHTTPProbe,
) guestGatewayHTTPProbe {
	expected := networkprobe.GatewayHTTPSettings{
		Source:  network.Address.Addr(),
		Gateway: network.Gateway.Address,
	}

	if validate == nil ||
		probe == nil ||
		network.Interface == "" ||
		!network.Address.IsValid() ||
		!network.Address.Contains(network.Gateway.Address) ||
		!expected.Valid() {
		return nil
	}

	return func(
		ctx context.Context,
		settings networkprobe.GatewayHTTPSettings,
	) error {
		if ctx == nil || settings != expected {
			return errGuestGatewayReadiness
		}

		if err := guestGatewayReadinessStatus(ctx); err != nil {
			return errors.Join(errGuestGatewayReadiness, err)
		}

		err := validate(ctx, network)

		if status := guestGatewayReadinessStatus(ctx); err != nil || status != nil {
			return errors.Join(
				errGuestGatewayReadiness,
				err,
				status,
			)
		}

		err = probe(ctx, settings)

		if status := guestGatewayReadinessStatus(ctx); err != nil || status != nil {
			return errors.Join(
				errGuestGatewayReadiness,
				err,
				status,
			)
		}

		return nil
	}
}
