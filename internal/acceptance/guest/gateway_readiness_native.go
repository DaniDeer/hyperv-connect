package guest

import (
	"context"
	"errors"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

type guestGatewayHTTPProbe func(
	context.Context,
	networkprobe.GatewayHTTPSettings,
) error

// waitGuestGatewayRetry performs a cancellable bounded retry wait.
func waitGuestGatewayRetry(
	ctx context.Context,
	delay time.Duration,
) error {
	if ctx == nil ||
		delay <= 0 ||
		delay > guestGatewayReadinessInterval {
		return errGuestGatewayReadiness
	}

	if err := guestGatewayReadinessStatus(ctx); err != nil {
		return err
	}

	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return guestGatewayReadinessStatus(ctx)
	}
}

// waitForNativeGuestGateway binds readiness to an owned service
// and the configured source-bound gateway HTTP observation.
func waitForNativeGuestGateway(
	ctx context.Context,
	service *guestServiceLifecycle,
	network profile.GuestNetworkProfile,
) error {
	return waitForNativeGuestGatewayWith(
		ctx,
		service,
		network,
		bindGuestDHCPGatewayProbe(
			network,
			validateGuestNetwork,
			networkprobe.ProbeGatewayHTTP,
		),
		waitGuestGatewayRetry,
	)
}

func waitForNativeGuestGatewayWith(
	ctx context.Context,
	service *guestServiceLifecycle,
	network profile.GuestNetworkProfile,
	probe guestGatewayHTTPProbe,
	wait func(context.Context, time.Duration) error,
) error {
	if ctx == nil ||
		!service.valid() ||
		!service.owned ||
		probe == nil ||
		wait == nil {
		return errGuestGatewayReadiness
	}

	settings := networkprobe.GatewayHTTPSettings{
		Source:  network.Address.Addr(),
		Gateway: network.Gateway.Address,
	}

	if !network.Address.IsValid() ||
		!settings.Valid() ||
		!network.Address.Contains(settings.Gateway) {
		return errGuestGatewayReadiness
	}

	if err := guestGatewayReadinessStatus(ctx); err != nil {
		return errors.Join(errGuestGatewayReadiness, err)
	}

	return waitForGuestGatewayWith(
		ctx,
		guestGatewayReadinessTimeout,
		guestGatewayReadinessOperations{
			observeService: func(
				execution context.Context,
			) (guestServiceState, error) {
				return service.runOperation(
					execution,
					guestServiceShow,
				)
			},
			probeHTTP: func(execution context.Context) error {
				return probe(execution, settings)
			},
			wait: wait,
		},
	)
}
