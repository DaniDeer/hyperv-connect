package guest

import (
	"context"
	"fmt"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

// guestNativeInitialPhaseOperations binds the qualified initial
// phase to a prepared managed service and native network probes.
//
// The service handle remains owned by the caller throughout
// successful and unsuccessful initial phase execution.
type guestNativeInitialPhaseOperations struct {
	startService func(
		context.Context,
		*guestServiceLifecycle,
	) error

	waitReady func(
		context.Context,
		profile.GuestNetworkProfile,
		*guestServiceLifecycle,
	) error

	localConnectivity func(
		context.Context,
		networkprobe.LocalConnectivitySettings,
	) error

	initialProbes func(
		context.Context,
		networkprobe.ExternalProbeSettings,
		bool,
	) (receipt.Counters, error)

	capacityProbes func(
		context.Context,
		networkprobe.ExternalProbeSettings,
		networkprobe.LocalConnectivitySettings,
	) error
}

func (operations guestNativeInitialPhaseOperations) valid() bool {
	return operations.startService != nil &&
		operations.waitReady != nil &&
		operations.localConnectivity != nil &&
		operations.initialProbes != nil &&
		operations.capacityProbes != nil
}

// validGuestNativeInitialPreflight verifies the prepared ownership
// contract and the consistency of duplicated network identities.
//
// Mode and complete probe settings validation remain the
// responsibility of the qualified initial phase composition.
func validGuestNativeInitialPreflight(
	prepared guestPreflight,
) bool {
	return prepared.service != nil &&
		prepared.service.valid() &&
		!prepared.service.owned &&
		!prepared.service.closed &&
		prepared.reportDirectory != "" &&
		prepared.network.Interface != "" &&
		prepared.network.Address.IsValid() &&
		prepared.network.Address.Addr() == prepared.local.Source &&
		prepared.network.Address.Contains(
			prepared.network.Gateway.Address,
		) &&
		prepared.network.Gateway.Address == prepared.local.Gateway &&
		prepared.network.Gateway.Name == prepared.local.GatewayName
}

// startGuestNativeInitialService preserves the lifecycle handle
// and verifies successful ownership acquisition before readiness.
func startGuestNativeInitialService(
	ctx context.Context,
	service *guestServiceLifecycle,
	start func(context.Context, *guestServiceLifecycle) error,
) error {
	if err := start(ctx, service); err != nil {
		return err
	}

	if !service.valid() || !service.owned || service.closed {
		return fmt.Errorf(
			"%w: managed guest service ownership not established",
			errGuestInitialPhase,
		)
	}

	return nil
}

// runNativeGuestInitialPhase executes the initial phase using
// qualified native service and network probe operations.
func runNativeGuestInitialPhase(
	ctx context.Context,
	prepared guestPreflight,
) (receipt.Counters, error) {
	return runNativeGuestInitialPhaseWith(
		ctx,
		prepared,
		guestNativeInitialPhaseOperations{
			startService: func(
				execution context.Context,
				service *guestServiceLifecycle,
			) error {
				return service.Start(execution)
			},
			waitReady: func(
				execution context.Context,
				network profile.GuestNetworkProfile,
				service *guestServiceLifecycle,
			) error {
				return waitForNativeGuestGateway(
					execution,
					service,
					network,
				)
			},
			localConnectivity: networkprobe.RunLocalConnectivity,
			initialProbes:     networkprobe.RunInitial,
			capacityProbes:    networkprobe.RunCapacity,
		},
	)
}

// runNativeGuestInitialPhaseWith binds prepared guest resources
// to the qualified initial phase orchestration.
//
// It must not close or release the caller's service handle.
func runNativeGuestInitialPhaseWith(
	ctx context.Context,
	prepared guestPreflight,
	operations guestNativeInitialPhaseOperations,
) (receipt.Counters, error) {
	if ctx == nil ||
		!validGuestNativeInitialPreflight(prepared) ||
		!operations.valid() {
		return receipt.Counters{}, errGuestInitialPhase
	}

	return runGuestInitialPhaseWith(
		ctx,
		prepared.mode,
		prepared.local,
		prepared.external,
		guestInitialPhaseOperations{
			startService: func(execution context.Context) error {
				return startGuestNativeInitialService(
					execution,
					prepared.service,
					operations.startService,
				)
			},
			waitReady: func(execution context.Context) error {
				return operations.waitReady(
					execution,
					prepared.network,
					prepared.service,
				)
			},
			localConnectivity: operations.localConnectivity,
			initialProbes:     operations.initialProbes,
			capacityProbes:    operations.capacityProbes,
		},
	)
}
