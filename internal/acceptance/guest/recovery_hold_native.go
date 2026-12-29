package guest

import (
	"context"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
)

// guestNativeRecoveryHoldAcquire acquires a native held flow
// through the independently qualified network probe API.
type guestNativeRecoveryHoldAcquire func(
	context.Context,
	networkprobe.ExternalProbeSettings,
) (*networkprobe.HeldFlow, error)

// bindNativeGuestRecoveryHeldFlow binds a native flow without
// copying its underlying ownership handle.
//
// A missing native flow produces no callable operations.
func bindNativeGuestRecoveryHeldFlow(
	flow *networkprobe.HeldFlow,
) guestRecoveryHeldFlow {
	if flow == nil {
		return guestRecoveryHeldFlow{}
	}

	return guestRecoveryHeldFlow{
		counters:        flow.Counters,
		holdForRecovery: flow.HoldForRecovery,
		closeFlow:       flow.Close,
	}
}

// openNativeGuestRecoveryHold acquires native TCP and UDP flows
// and transfers exclusive ownership to the recovery worker.
func openNativeGuestRecoveryHold(
	ctx context.Context,
	settings networkprobe.ExternalProbeSettings,
) (*guestRecoveryHold, error) {
	return openNativeGuestRecoveryHoldWith(
		ctx,
		settings,
		networkprobe.OpenHeldFlow,
	)
}

// openNativeGuestRecoveryHoldWith delegates resource validation,
// partial acquisition cleanup, and worker ownership transfer to
// the qualified recovery hold composition.
//
// A non-nil acquired flow is retained even when acquisition
// returns an error. The qualified coordinator then releases
// that partially acquired resource without starting a worker.
func openNativeGuestRecoveryHoldWith(
	ctx context.Context,
	settings networkprobe.ExternalProbeSettings,
	acquire guestNativeRecoveryHoldAcquire,
) (*guestRecoveryHold, error) {
	if acquire == nil {
		return nil, errGuestRecoveryHold
	}

	return openGuestRecoveryHoldWith(
		ctx,
		settings,
		func(
			execution context.Context,
			settings networkprobe.ExternalProbeSettings,
		) (guestRecoveryHeldFlow, error) {
			flow, err := acquire(execution, settings)

			return bindNativeGuestRecoveryHeldFlow(flow), err
		},
	)
}
