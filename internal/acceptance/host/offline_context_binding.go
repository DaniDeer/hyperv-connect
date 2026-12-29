package host

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/hostevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/shutdown"
)

type hostOfflineShutdownObservation struct {
	expected hostevidence.ShutdownExpectation
	ready    receipt.Receipt
	stopped  receipt.Receipt
	accepted receipt.Receipt
}

type hostOfflineEvidenceIdentity struct {
	instanceID    string
	vmID          string
	runtimeCount  uint64
	consoleDigest [sha256.Size]byte
	fileDigest    [sha256.Size]byte
}

// qualifiedOfflineShutdown exposes retained observations only after
// the coordinator has completed the correlated shutdown sequence.
func (c *hostShutdownCoordinator) qualifiedOfflineShutdown() (
	hostOfflineShutdownObservation,
	error,
) {
	if c == nil || c.state == nil ||
		c.state.State() != shutdown.HostCompleted ||
		!c.offline.expected.Valid() {
		return hostOfflineShutdownObservation{}, errInvalidHostOfflineContext
	}

	if err := receipt.ValidateCompletion(
		c.offline.ready,
		c.offline.stopped,
		c.offline.accepted,
	); err != nil {
		return hostOfflineShutdownObservation{}, errors.Join(
			errInvalidHostOfflineContext, err,
		)
	}

	return c.offline, nil
}

func hostOfflineContextFromShutdown(
	mode profile.Mode,
	baseline hostCapacityBaseline,
	destinations evidenceDestinations,
	observation hostOfflineShutdownObservation,
	verified hostOfflineEvidenceIdentity,
) (hostOfflineContext, error) {
	if !isCleanAbsolutePath(destinations.workingDirectory) ||
		!isCleanAbsolutePath(destinations.consolePath) ||
		!isCleanAbsolutePath(destinations.filePath) ||
		filepath.Dir(destinations.consolePath) != destinations.workingDirectory ||
		filepath.Dir(destinations.filePath) != destinations.workingDirectory {
		return hostOfflineContext{}, errInvalidHostOfflineContext
	}

	expected := observation.expected

	if verified.instanceID != expected.InstanceID ||
		verified.vmID != expected.VMID ||
		verified.runtimeCount != expected.RuntimeID ||
		observation.stopped.ConsoleSHA256 != hex.EncodeToString(
			verified.consoleDigest[:],
		) {
		return hostOfflineContext{}, errInvalidHostOfflineContext
	}

	value := hostOfflineContext{
		mode:       mode,
		consoleLog: filepath.Base(destinations.consolePath),
		fileLog:    filepath.Base(destinations.filePath),
		fileDigest: verified.fileDigest,
		ready:      observation.ready,
		stopped:    observation.stopped,
		accepted:   observation.accepted,
		shutdown:   expected,
		capacity:   baseline,
	}

	if !value.valid() {
		return hostOfflineContext{}, errInvalidHostOfflineContext
	}

	return value, nil
}

func publishBoundHostOfflineContext(
	ctx context.Context,
	mode profile.Mode,
	baseline hostCapacityBaseline,
	destinations evidenceDestinations,
	observation hostOfflineShutdownObservation,
	verified hostOfflineEvidenceIdentity,
) error {
	if ctx == nil {
		return errInvalidHostOfflineContext
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	value, err := hostOfflineContextFromShutdown(
		mode, baseline, destinations, observation, verified,
	)
	if err != nil {
		return errors.Join(err, ctx.Err())
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	err = publishHostOfflineContext(
		destinations.workingDirectory,
		value,
	)

	return errors.Join(err, ctx.Err())
}
