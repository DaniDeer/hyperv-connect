package guest

import (
	"context"
	"errors"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

// guestNativeTransportRecoveryOperations binds native gateway
// observations and the measurement clock.
//
// Service and held-flow lifecycle operations deliberately remain
// with their concrete, independently qualified resource owners.
type guestNativeTransportRecoveryOperations struct {
	verifyInitial func(
		context.Context,
		profile.GuestNetworkProfile,
	) error

	awaitInterrupted func(
		context.Context,
		profile.GuestNetworkProfile,
	) error

	awaitRecovered func(
		context.Context,
		profile.GuestNetworkProfile,
	) error

	now func() time.Time
}

func (operations guestNativeTransportRecoveryOperations) valid() bool {
	return operations.verifyInitial != nil &&
		operations.awaitInterrupted != nil &&
		operations.awaitRecovered != nil &&
		operations.now != nil
}

// validGuestNativeTransportRecoveryPreflight verifies the
// service ownership and relevant prepared network identities.
//
// Recovery does not repeat external probe or report acquisition.
func validGuestNativeTransportRecoveryPreflight(
	prepared guestPreflight,
) bool {
	_, networkValid := guestNativeGatewayRecoverySettings(
		prepared.network,
	)

	return prepared.service != nil &&
		prepared.service.valid() &&
		prepared.service.owned &&
		!prepared.service.closed &&
		prepared.reportDirectory != "" &&
		networkValid &&
		prepared.network.Interface != "" &&
		prepared.network.Gateway.Name != "" &&
		prepared.network.Address.Addr() == prepared.local.Source &&
		prepared.network.Gateway.Address == prepared.local.Gateway &&
		prepared.network.Gateway.Name == prepared.local.GatewayName
}

// guestNativeTransportRecoveryHoldStatus verifies the mode-specific
// held-flow ownership contract.
//
// A completed worker publishes its immutable result through Done.
// Its original failure must remain observable without cancelling
// or otherwise modifying the caller-owned resource.
func guestNativeTransportRecoveryHoldStatus(
	ctx context.Context,
	mode profile.Mode,
	hold *guestRecoveryHold,
) error {
	switch mode {
	case profile.ModeStandard:
		if hold != nil {
			return errInvalidGuestTransportRecovery
		}

		return nil

	case profile.ModeCapacity:
		if !hold.valid() {
			return errInvalidGuestTransportRecovery
		}

	default:
		return errInvalidGuestTransportRecovery
	}

	select {
	case <-hold.Done():
		return errors.Join(
			errInvalidGuestTransportRecovery,
			hold.wait(ctx),
		)

	default:
		if hold.releaseRequested {
			return errInvalidGuestTransportRecovery
		}
	}

	return nil
}

// stopGuestNativeTransportRecoveryService revalidates the held
// resource immediately before deliberately interrupting transport.
func stopGuestNativeTransportRecoveryService(
	ctx context.Context,
	prepared guestPreflight,
	hold *guestRecoveryHold,
) error {
	if err := guestNativeTransportRecoveryHoldStatus(
		ctx,
		prepared.mode,
		hold,
	); err != nil {
		return err
	}

	return prepared.service.Stop(ctx)
}

// releaseGuestNativeTransportRecoveryHold verifies that the held
// resource remains eligible for coordinated release.
func releaseGuestNativeTransportRecoveryHold(
	ctx context.Context,
	hold *guestRecoveryHold,
) error {
	if err := guestNativeTransportRecoveryHoldStatus(
		ctx,
		profile.ModeCapacity,
		hold,
	); err != nil {
		return err
	}

	return hold.Release(ctx)
}

// bindGuestNativeTransportRecoveryOperations delegates stage
// ordering and deadline ownership to the qualified coordinator.
func bindGuestNativeTransportRecoveryOperations(
	prepared guestPreflight,
	hold *guestRecoveryHold,
	native guestNativeTransportRecoveryOperations,
) guestTransportRecoveryOperations {
	operations := guestTransportRecoveryOperations{
		authorize: prepared.service.Authorize,

		verifyInitial: func(ctx context.Context) error {
			return native.verifyInitial(ctx, prepared.network)
		},

		stopService: func(ctx context.Context) error {
			return stopGuestNativeTransportRecoveryService(
				ctx,
				prepared,
				hold,
			)
		},

		awaitInterrupted: func(ctx context.Context) error {
			return native.awaitInterrupted(ctx, prepared.network)
		},

		startService: prepared.service.Start,

		awaitRecovered: func(ctx context.Context) error {
			return native.awaitRecovered(ctx, prepared.network)
		},

		now: native.now,
	}

	if prepared.mode == profile.ModeCapacity {
		operations.releaseHold = func(ctx context.Context) error {
			return releaseGuestNativeTransportRecoveryHold(
				ctx,
				hold,
			)
		}
	}

	return operations
}

// runNativeGuestTransportRecovery composes the qualified service,
// held flow and gateway observation components.
//
// The caller retains cleanup responsibility throughout recovery,
// including any partially completed ownership transition.
func runNativeGuestTransportRecovery(
	ctx context.Context,
	prepared guestPreflight,
	hold *guestRecoveryHold,
) (guestTransportRecoveryResult, error) {
	return runNativeGuestTransportRecoveryWith(
		ctx,
		prepared,
		hold,
		guestNativeTransportRecoveryOperations{
			verifyInitial:    verifyNativeGuestGatewayRecoveryInitial,
			awaitInterrupted: waitForNativeGuestGatewayInterruption,
			awaitRecovered:   waitForNativeGuestGatewayRestoration,
			now:              time.Now,
		},
	)
}

func runNativeGuestTransportRecoveryWith(
	ctx context.Context,
	prepared guestPreflight,
	hold *guestRecoveryHold,
	operations guestNativeTransportRecoveryOperations,
) (guestTransportRecoveryResult, error) {
	if ctx == nil ||
		!validGuestNativeTransportRecoveryPreflight(prepared) ||
		!operations.valid() {
		return guestTransportRecoveryResult{},
			errInvalidGuestTransportRecovery
	}

	if err := guestNativeTransportRecoveryHoldStatus(
		ctx,
		prepared.mode,
		hold,
	); err != nil {
		return guestTransportRecoveryResult{}, errors.Join(
			err,
			guestTransportRecoveryStatus(
				ctx,
				"recovery ownership",
				nil,
			),
		)
	}

	return runGuestTransportRecoveryWith(
		ctx,
		prepared.mode,
		bindGuestNativeTransportRecoveryOperations(
			prepared,
			hold,
			operations,
		),
	)
}
