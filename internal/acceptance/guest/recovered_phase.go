package guest

import (
	"context"
	"errors"
	"fmt"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var (
	errInvalidGuestRecoveredPhase = errors.New(
		"invalid guest recovered connectivity phase",
	)

	errGuestRecoveredPhase = errors.New(
		"guest recovered connectivity phase failed",
	)

	errInvalidGuestRecoveredCounters = errors.New(
		"invalid recovered guest connectivity counters",
	)
)

// guestRecoveredPhaseOperations contains only the operations
// required to qualify restored local and external connectivity.
type guestRecoveredPhaseOperations struct {
	localConnectivity func(
		context.Context,
		networkprobe.LocalConnectivitySettings,
	) error

	recoveredProbes func(
		context.Context,
		networkprobe.ExternalProbeSettings,
		bool,
	) (receipt.Counters, error)
}

func (operations guestRecoveredPhaseOperations) valid() bool {
	return operations.localConnectivity != nil &&
		operations.recoveredProbes != nil
}

// validGuestRecoveredPhaseSettings requires consistent source
// identities across independently validated probe configurations.
func validGuestRecoveredPhaseSettings(
	mode profile.Mode,
	local networkprobe.LocalConnectivitySettings,
	external networkprobe.ExternalProbeSettings,
) bool {
	return (mode == profile.ModeStandard ||
		mode == profile.ModeCapacity) &&
		local.Valid() &&
		external.Valid() &&
		local.Source == external.Source
}

// guestRecoveredPhaseStatus preserves the failed stage together
// with its original operation and concurrent context failures.
func guestRecoveredPhaseStatus(
	ctx context.Context,
	stage string,
	operationErr error,
) error {
	failure := errors.Join(
		operationErr,
		guestTransportRecoveryContextError(ctx),
	)

	if failure == nil {
		return nil
	}

	return errors.Join(
		errGuestRecoveredPhase,
		fmt.Errorf("%s: %w", stage, failure),
	)
}

// validGuestRecoveredCounters requires one independently completed,
// balanced DNS exchange with positive transfer counters.
func validGuestRecoveredCounters(counters receipt.Counters) bool {
	return counters.SentDatagrams == 1 &&
		counters.ReceivedDatagrams == 1 &&
		counters.SentBytes > 0 &&
		counters.ReceivedBytes > 0
}

// runGuestRecoveredLocalConnectivity qualifies the restored local
// services before any recovered external probes may begin.
func runGuestRecoveredLocalConnectivity(
	ctx context.Context,
	settings networkprobe.LocalConnectivitySettings,
	operation func(
		context.Context,
		networkprobe.LocalConnectivitySettings,
	) error,
) error {
	if err := guestRecoveredPhaseStatus(
		ctx,
		"recovered local connectivity",
		nil,
	); err != nil {
		return err
	}

	return guestRecoveredPhaseStatus(
		ctx,
		"recovered local connectivity",
		operation(ctx, settings),
	)
}

// runGuestRecoveredExternalProbes retains the mode-specific
// admission contract and publishes only fully validated counters.
func runGuestRecoveredExternalProbes(
	ctx context.Context,
	mode profile.Mode,
	settings networkprobe.ExternalProbeSettings,
	operation func(
		context.Context,
		networkprobe.ExternalProbeSettings,
		bool,
	) (receipt.Counters, error),
) (receipt.Counters, error) {
	if err := guestRecoveredPhaseStatus(
		ctx,
		"recovered external connectivity",
		nil,
	); err != nil {
		return receipt.Counters{}, err
	}

	counters, probeErr := operation(
		ctx,
		settings,
		mode == profile.ModeCapacity,
	)

	if probeErr == nil && !validGuestRecoveredCounters(counters) {
		probeErr = errInvalidGuestRecoveredCounters
	}

	if err := guestRecoveredPhaseStatus(
		ctx,
		"recovered external connectivity",
		probeErr,
	); err != nil {
		return receipt.Counters{}, err
	}

	return counters, nil
}

// runGuestRecoveredPhaseWith independently qualifies restored
// connectivity after successful managed transport recovery.
//
// The phase returns counters only after all required probes
// complete successfully within their caller context.
func runGuestRecoveredPhaseWith(
	ctx context.Context,
	mode profile.Mode,
	local networkprobe.LocalConnectivitySettings,
	external networkprobe.ExternalProbeSettings,
	operations guestRecoveredPhaseOperations,
) (receipt.Counters, error) {
	if ctx == nil ||
		!validGuestRecoveredPhaseSettings(mode, local, external) ||
		!operations.valid() {
		return receipt.Counters{}, errInvalidGuestRecoveredPhase
	}

	if err := runGuestRecoveredLocalConnectivity(
		ctx,
		local,
		operations.localConnectivity,
	); err != nil {
		return receipt.Counters{}, err
	}

	return runGuestRecoveredExternalProbes(
		ctx,
		mode,
		external,
		operations.recoveredProbes,
	)
}
