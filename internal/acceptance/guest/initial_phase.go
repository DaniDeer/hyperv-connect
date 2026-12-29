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
	errGuestInitialPhase = errors.New(
		"guest initial acceptance phase failed",
	)

	errInvalidGuestInitialCounters = errors.New(
		"invalid guest initial DNS counters",
	)
)

const guestInitialDNSExchanges int64 = 4

// guestInitialPhaseOperations contains the independently qualified
// service lifecycle, readiness, and network probe operations.
//
// The caller retains service ownership and cleanup responsibility,
// including when the initial phase fails after service acquisition.
type guestInitialPhaseOperations struct {
	startService func(context.Context) error
	waitReady    func(context.Context) error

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

func (operations guestInitialPhaseOperations) valid() bool {
	return operations.startService != nil &&
		operations.waitReady != nil &&
		operations.localConnectivity != nil &&
		operations.initialProbes != nil &&
		operations.capacityProbes != nil
}

// guestInitialPhaseStatus preserves operation failures and context
// termination without returning successful partial phase results.
func guestInitialPhaseStatus(
	ctx context.Context,
	operationErr error,
) error {
	contextErr := ctx.Err()

	if operationErr == nil && contextErr == nil {
		return nil
	}

	return errors.Join(
		errGuestInitialPhase,
		operationErr,
		contextErr,
	)
}

// validGuestInitialCounters verifies the fixed initial probe
// exchange contract without assuming equal request and response
// byte counts.
func validGuestInitialCounters(counters receipt.Counters) bool {
	return counters.SentDatagrams == guestInitialDNSExchanges &&
		counters.ReceivedDatagrams == guestInitialDNSExchanges &&
		counters.SentBytes > 0 &&
		counters.ReceivedBytes > 0
}

// runGuestInitialPhaseStep checks cancellation before and after
// invoking a mandatory phase operation.
func runGuestInitialPhaseStep(
	ctx context.Context,
	name string,
	operation func(context.Context) error,
) error {
	if err := guestInitialPhaseStatus(ctx, nil); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}

	if err := guestInitialPhaseStatus(
		ctx,
		operation(ctx),
	); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}

	return nil
}

// runGuestInitialPhaseProbes executes initial external probes and,
// only in capacity mode, the additional capacity qualification.
//
// Counters are discarded if the selected probe sequence does not
// complete successfully.
func runGuestInitialPhaseProbes(
	ctx context.Context,
	mode profile.Mode,
	local networkprobe.LocalConnectivitySettings,
	external networkprobe.ExternalProbeSettings,
	operations guestInitialPhaseOperations,
) (receipt.Counters, error) {
	if err := guestInitialPhaseStatus(ctx, nil); err != nil {
		return receipt.Counters{}, err
	}

	capacity := mode == profile.ModeCapacity

	counters, err := operations.initialProbes(
		ctx,
		external,
		capacity,
	)

	if status := guestInitialPhaseStatus(ctx, err); status != nil {
		return receipt.Counters{}, fmt.Errorf(
			"initial external probes: %w",
			status,
		)
	}

	if !validGuestInitialCounters(counters) {
		return receipt.Counters{}, errors.Join(
			errGuestInitialPhase,
			errInvalidGuestInitialCounters,
		)
	}

	if capacity {
		err := runGuestInitialPhaseStep(
			ctx,
			"capacity probes",
			func(execution context.Context) error {
				return operations.capacityProbes(
					execution,
					external,
					local,
				)
			},
		)

		if err != nil {
			return receipt.Counters{}, err
		}
	}

	return counters, nil
}

// runGuestInitialPhaseWith executes the initial guest acceptance
// sequence. Successful counters are transferred only after all
// mandatory operations for the selected mode have completed.
func runGuestInitialPhaseWith(
	ctx context.Context,
	mode profile.Mode,
	local networkprobe.LocalConnectivitySettings,
	external networkprobe.ExternalProbeSettings,
	operations guestInitialPhaseOperations,
) (receipt.Counters, error) {
	if ctx == nil ||
		(mode != profile.ModeStandard &&
			mode != profile.ModeCapacity) ||
		!local.Valid() ||
		!external.Valid() ||
		local.Source != external.Source ||
		!operations.valid() {
		return receipt.Counters{}, errGuestInitialPhase
	}

	steps := []struct {
		name      string
		operation func(context.Context) error
	}{
		{
			name:      "start managed guest service",
			operation: operations.startService,
		},
		{
			name:      "guest gateway readiness",
			operation: operations.waitReady,
		},
		{
			name: "local guest connectivity",
			operation: func(execution context.Context) error {
				return operations.localConnectivity(
					execution,
					local,
				)
			},
		},
	}

	for _, step := range steps {
		err := runGuestInitialPhaseStep(
			ctx,
			step.name,
			step.operation,
		)

		if err != nil {
			return receipt.Counters{}, err
		}
	}

	return runGuestInitialPhaseProbes(
		ctx,
		mode,
		local,
		external,
		operations,
	)
}
