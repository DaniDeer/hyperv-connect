package host

import (
	"context"
	"crypto/sha256"
	"errors"
	"path/filepath"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/exitevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/hostevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

// ownedHostShutdownEvidence preserves the qualified final evidence
// while adapting its operations to the shutdown coordinator.
type ownedHostShutdownEvidence struct {
	hostevidence.VerifiedHostShutdownEvidence
}

func (v ownedHostShutdownEvidence) ConsoleDigest() [sha256.Size]byte {
	return v.HostEvidence().ConsoleDigest()
}

// bindOwnedHostShutdownOperations binds shutdown operations to
// one acquired host process and its associated evidence destinations.
//
// Binding neither terminates the process nor publishes evidence.
func bindOwnedHostShutdownOperations(
	owned *hostProcess,
	destinations evidenceDestinations,
	termination *hostTermination,
	input operator.ByteInput,
	output operator.LineOutput,
) (hostShutdownOperations, error) {
	return bindOwnedHostShutdownOperationsWithVerifier(
		owned,
		destinations,
		termination,
		input,
		output,
		hostevidence.VerifyHostShutdownEvidence,
	)
}

// bindOwnedHostShutdownOperationsWithVerifier preserves process
// ownership while selecting the final evidence verification contract.
func bindOwnedHostShutdownOperationsWithVerifier(
	owned *hostProcess,
	destinations evidenceDestinations,
	termination *hostTermination,
	input operator.ByteInput,
	output operator.LineOutput,
	verify hostShutdownFinalVerifier,
) (hostShutdownOperations, error) {
	if owned == nil ||
		termination == nil ||
		!termination.valid() ||
		termination.interruptAttempted ||
		termination.cleanupStarted ||
		input == nil ||
		output == nil ||
		verify == nil {
		return hostShutdownOperations{},
			errHostShutdownCoordinationUnavailable
	}

	observer, err := newHostReadinessObserver(owned)
	if err != nil {
		return hostShutdownOperations{}, err
	}

	if observer.done != termination.operations.done {
		return hostShutdownOperations{},
			errHostShutdownCoordinationUnavailable
	}

	if !isCleanAbsolutePath(destinations.workingDirectory) ||
		observer.path != destinations.consolePath ||
		filepath.Dir(destinations.consolePath) != destinations.workingDirectory ||
		filepath.Dir(destinations.filePath) != destinations.workingDirectory {
		return hostShutdownOperations{},
			errInvalidEvidenceDestination
	}

	if err := validateDistinctEvidenceDestinations(
		destinations.consolePath,
		destinations.filePath,
	); err != nil {
		return hostShutdownOperations{}, err
	}

	if err := validateHostExitEvidenceDestination(
		destinations,
	); err != nil {
		return hostShutdownOperations{}, err
	}

	return hostShutdownOperations{
		waitForBaseline: observer.waitForShutdownBaseline,
		waitForActive:   observer.waitForShutdownActive,
		input:           input,
		output:          output,
		termination:     termination,
		verifyFinal: func(
			expected hostevidence.ShutdownExpectation,
		) (hostShutdownVerified, error) {
			verified, err := verify(
				destinations.consolePath,
				destinations.filePath,
				expected,
			)
			if err != nil {
				return nil, err
			}

			return ownedHostShutdownEvidence{
				VerifiedHostShutdownEvidence: verified,
			}, nil
		},
		publishExit: func(
			exit process.ExitResult,
			digest [sha256.Size]byte,
		) error {
			return exitevidence.Publish(
				destinations.consolePath,
				exit,
				digest,
			)
		},
		now: observer.now,
	}, nil
}

// coordinateOwnedHostShutdown transfers shutdown and cleanup
// responsibility for an acquired host process to the coordinator.
//
// Once termination ownership is established, construction failures
// also trigger cleanup. The caller must not perform a second
// termination sequence after transferring that responsibility.
func coordinateOwnedHostShutdown(
	ctx context.Context,
	runID string,
	owned *hostProcess,
	destinations evidenceDestinations,
	input operator.ByteInput,
	output operator.LineOutput,
) (hostevidence.VerifiedHostShutdownEvidence, error) {
	termination, err := newHostTermination(owned)
	if err != nil {
		return hostevidence.VerifiedHostShutdownEvidence{}, err
	}

	return coordinateOwnedHostShutdownWithTermination(
		ctx,
		runID,
		owned,
		destinations,
		termination,
		input,
		output,
		hostevidence.VerifyHostShutdownEvidence,
	)
}

// coordinateOwnedHostShutdownWithTermination accepts ownership of
// the termination coordinator established at process acquisition.
//
// Unrelated or previously consumed termination coordinators are
// rejected without performing operations on their processes.
// For a valid transfer, all subsequent failures own cleanup.
func coordinateOwnedHostShutdownWithTermination(
	ctx context.Context,
	runID string,
	owned *hostProcess,
	destinations evidenceDestinations,
	termination *hostTermination,
	input operator.ByteInput,
	output operator.LineOutput,
	verify hostShutdownFinalVerifier,
) (hostevidence.VerifiedHostShutdownEvidence, error) {
	verified, _, err := coordinateOwnedHostShutdownWithObservation(
		ctx, runID, owned, destinations, termination, input, output, verify,
	)

	return verified, err
}

// coordinateOwnedHostShutdownWithObservation preserves the same
// shutdown ownership contract and additionally returns the retained
// observations from a successfully completed coordinator.
func coordinateOwnedHostShutdownWithObservation(
	ctx context.Context,
	runID string,
	owned *hostProcess,
	destinations evidenceDestinations,
	termination *hostTermination,
	input operator.ByteInput,
	output operator.LineOutput,
	verify hostShutdownFinalVerifier,
) (
	hostevidence.VerifiedHostShutdownEvidence,
	hostOfflineShutdownObservation,
	error,
) {
	if !ownsHostTermination(owned, termination) {
		return hostevidence.VerifiedHostShutdownEvidence{}, hostOfflineShutdownObservation{},
			errHostShutdownCoordinationUnavailable
	}

	operations, err := bindOwnedHostShutdownOperationsWithVerifier(
		owned,
		destinations,
		termination,
		input,
		output,
		verify,
	)
	if err != nil {
		return hostevidence.VerifiedHostShutdownEvidence{}, hostOfflineShutdownObservation{},
			errors.Join(err, termination.cleanup()) //nolint:contextcheck // Cleanup must survive acceptance cancellation.
	}

	coordinator, err := newHostShutdownCoordinator(
		runID,
		operations,
	)
	if err != nil {
		return hostevidence.VerifiedHostShutdownEvidence{}, hostOfflineShutdownObservation{},
			errors.Join(err, termination.cleanup()) //nolint:contextcheck // Cleanup must survive acceptance cancellation.
	}

	// The coordinator owns all subsequent failure cleanup.
	verified, err := coordinator.run(ctx)
	if err != nil {
		return hostevidence.VerifiedHostShutdownEvidence{}, hostOfflineShutdownObservation{}, err
	}

	result, ok := verified.(ownedHostShutdownEvidence)
	if !ok {
		return hostevidence.VerifiedHostShutdownEvidence{}, hostOfflineShutdownObservation{},
			errHostShutdownCoordinationUnavailable
	}

	observation, err := coordinator.qualifiedOfflineShutdown()
	if err != nil {
		return hostevidence.VerifiedHostShutdownEvidence{},
			hostOfflineShutdownObservation{}, err
	}

	return result.VerifiedHostShutdownEvidence, observation, nil
}
