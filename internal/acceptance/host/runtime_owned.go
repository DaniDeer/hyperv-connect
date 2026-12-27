package host

import (
	"context"
	"errors"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

type hostGuestAnnouncement func(context.Context, <-chan struct{}) error

// ownsHostTermination identifies an unused termination coordinator
// associated with the completion signal of the acquired process.
func ownsHostTermination(
	owned *hostProcess,
	termination *hostTermination,
) bool {
	return owned != nil &&
		owned.process != nil &&
		termination.valid() &&
		termination.operations.done == owned.process.Done() &&
		!termination.interruptAttempted &&
		!termination.cleanupStarted
}

// bindOwnedHostRuntimeOperations binds all readiness operations
// and shutdown ownership to the same acquired host process.
//
// Binding itself performs no readiness observation, communication,
// termination, or evidence publication.
func bindOwnedHostRuntimeOperations(
	owned *hostProcess,
	destinations evidenceDestinations,
	termination *hostTermination,
	input operator.ByteInput,
	output operator.LineOutput,
	announce hostGuestAnnouncement,
) (hostRuntimeOperations, error) {
	if !ownsHostTermination(owned, termination) || announce == nil {
		return hostRuntimeOperations{}, errHostRuntimeUnavailable
	}

	// Validate the existing shutdown process and destination contract
	// before permitting the runtime to begin.
	if _, err := bindOwnedHostShutdownOperations(
		owned,
		destinations,
		termination,
		input,
		output,
	); err != nil {
		return hostRuntimeOperations{}, err
	}

	observer, err := newHostReadinessObserver(owned)
	if err != nil {
		return hostRuntimeOperations{}, err
	}

	return hostRuntimeOperations{
		done:            observer.done,
		waitForListener: observer.waitForListener,
		announceGuest: func(ctx context.Context) error {
			return announce(ctx, observer.done)
		},
		waitForInitialConnectivity: observer.waitForInitialConnectivity,
		waitForCapacityBaseline:    observer.waitForCapacityBaseline,
		waitForCapacitySaturation:  observer.waitForCapacitySaturation,
		waitForRecovery:            observer.waitForRecovery,
		shutdown: func(
			ctx context.Context,
			runID string,
			verify hostShutdownFinalVerifier,
		) error {
			_, err := coordinateOwnedHostShutdownWithTermination(
				ctx,
				runID,
				owned,
				destinations,
				termination,
				input,
				output,
				verify,
			)

			return err
		},
		cleanup: termination.cleanup,
	}, nil
}

// runOwnedHostRuntime establishes termination ownership immediately
// after process acquisition and preserves it throughout acceptance.
//
// Once runtime orchestration begins, it owns all subsequent cleanup
// until ownership transfers to the shutdown coordinator.
func runOwnedHostRuntime(
	ctx context.Context,
	mode profile.Mode,
	runID string,
	owned *hostProcess,
	destinations evidenceDestinations,
	input operator.ByteInput,
	output operator.LineOutput,
	announce hostGuestAnnouncement,
) error {
	termination, err := newHostTermination(owned)
	if err != nil {
		return err
	}

	operations, err := bindOwnedHostRuntimeOperations(
		owned,
		destinations,
		termination,
		input,
		output,
		announce,
	)
	if err != nil {
		return errors.Join(err, termination.cleanup()) //nolint:contextcheck // Cleanup owns independent deadlines.
	}

	return runHostRuntime(ctx, mode, runID, operations)
}
