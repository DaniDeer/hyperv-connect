package guest

import (
	"context"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

// runNativeGuestRecoveredPhase qualifies restored connectivity
// through the already prepared and owned managed guest service.
func runNativeGuestRecoveredPhase(
	ctx context.Context,
	prepared guestPreflight,
) (receipt.Counters, error) {
	return runNativeGuestRecoveredPhaseWith(
		ctx,
		prepared,
		guestRecoveredPhaseOperations{
			localConnectivity: networkprobe.RunLocalConnectivity,
			recoveredProbes:   networkprobe.RunRecovered,
		},
	)
}

// runNativeGuestRecoveredPhaseWith binds the qualified recovered
// phase to the prepared ownership and network identity contract.
//
// Service ownership remains with the caller. No service lifecycle
// operation is executed by recovered connectivity qualification.
func runNativeGuestRecoveredPhaseWith(
	ctx context.Context,
	prepared guestPreflight,
	operations guestRecoveredPhaseOperations,
) (receipt.Counters, error) {
	// The native recovery preflight predicate establishes the
	// same owned-service and prepared-network contract required
	// by this post-recovery phase.
	if ctx == nil ||
		!validGuestNativeTransportRecoveryPreflight(prepared) {
		return receipt.Counters{}, errInvalidGuestRecoveredPhase
	}

	return runGuestRecoveredPhaseWith(
		ctx,
		prepared.mode,
		prepared.local,
		prepared.external,
		operations,
	)
}
