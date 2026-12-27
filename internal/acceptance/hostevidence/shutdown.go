package hostevidence

import (
	"errors"
	"fmt"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

const maxShutdownProbeCounter = 1<<63 - 1

var errInvalidShutdownProbe = errors.New(
	"host evidence: invalid shutdown probe",
)

// ShutdownExpectation identifies the previously qualified live
// shutdown baseline and active runtime observation.
type ShutdownExpectation struct {
	InstanceID          string
	VMID                string
	RuntimeID           uint64
	BaselineTime        time.Time
	ReadinessAcceptedAt time.Time
	ActiveTime          time.Time
	TCPRequests         uint64
	UDPRequests         uint64
}

func (e ShutdownExpectation) valid() bool {
	return isHostEvidenceReference(e.InstanceID) &&
		isHostEvidenceReference(e.VMID) &&
		e.RuntimeID == 2 &&
		!e.BaselineTime.IsZero() &&
		!e.ReadinessAcceptedAt.IsZero() &&
		!e.ActiveTime.IsZero() &&
		!e.ReadinessAcceptedAt.Before(e.BaselineTime) &&
		e.ActiveTime.After(e.ReadinessAcceptedAt) &&
		e.TCPRequests < maxShutdownProbeCounter &&
		e.UDPRequests > 0 &&
		e.UDPRequests < maxShutdownProbeCounter
}

// ShutdownProbeCounters contains the directional UDP transfer
// observations of the correlated shutdown probe.
type ShutdownProbeCounters struct {
	SentDatagrams     uint64
	ReceivedDatagrams uint64
	SentBytes         uint64
	ReceivedBytes     uint64
}

// VerifiedHostShutdownEvidence contains independently qualified
// final host evidence and correlated shutdown probe observations.
type VerifiedHostShutdownEvidence struct {
	hostEvidence VerifiedHostEvidence
	probe        ShutdownProbeCounters
}

// HostEvidence returns the independently qualified host evidence.
func (v VerifiedHostShutdownEvidence) HostEvidence() VerifiedHostEvidence {
	return v.hostEvidence
}

// ProbeCounters returns the correlated UDP shutdown observations.
func (v VerifiedHostShutdownEvidence) ProbeCounters() ShutdownProbeCounters {
	return v.probe
}

// VerifyHostShutdownEvidence verifies both final logging sinks and
// their correlation with the previously qualified shutdown observations.
func VerifyHostShutdownEvidence(
	consolePath string,
	filePath string,
	expected ShutdownExpectation,
) (VerifiedHostShutdownEvidence, error) {
	if !expected.valid() {
		return VerifiedHostShutdownEvidence{}, errInvalidShutdownProbe
	}

	console, file, err := readHostEvidenceSnapshots(
		consolePath,
		filePath,
	)
	if err != nil {
		return VerifiedHostShutdownEvidence{}, err
	}

	return verifyObservedShutdownEvidence(console, file, expected)
}

func verifyObservedShutdownEvidence(
	console evidence.Snapshot,
	file evidence.Snapshot,
	expected ShutdownExpectation,
) (VerifiedHostShutdownEvidence, error) {
	host, err := verifyHostEvidenceSnapshots(console, file)
	if err != nil {
		return VerifiedHostShutdownEvidence{}, err
	}

	if host.InstanceID() != expected.InstanceID ||
		host.VMID() != expected.VMID ||
		host.RuntimeCount() != expected.RuntimeID {
		return VerifiedHostShutdownEvidence{}, errInvalidShutdownProbe
	}

	consoleProbe, err := evaluateShutdownProbe(console, expected)
	if err != nil {
		return VerifiedHostShutdownEvidence{}, fmt.Errorf(
			"host evidence: console shutdown probe: %w", err,
		)
	}

	fileProbe, err := evaluateShutdownProbe(file, expected)
	if err != nil {
		return VerifiedHostShutdownEvidence{}, fmt.Errorf(
			"host evidence: file shutdown probe: %w", err,
		)
	}

	if consoleProbe != fileProbe {
		return VerifiedHostShutdownEvidence{}, errInvalidShutdownProbe
	}

	return VerifiedHostShutdownEvidence{
		hostEvidence: host,
		probe:        consoleProbe,
	}, nil
}

func evaluateShutdownProbe(
	snapshot evidence.Snapshot,
	expected ShutdownExpectation,
) (ShutdownProbeCounters, error) {
	if !expected.valid() {
		return ShutdownProbeCounters{}, errInvalidShutdownProbe
	}

	observation := shutdownProbeObservation{
		expected:    expected,
		tcpRequests: expected.TCPRequests,
		udpRequests: expected.UDPRequests,
	}

	identity, err := visitHostRecords(
		snapshot,
		observation.observe,
	)
	if err != nil {
		if errors.Is(err, errInvalidShutdownProbe) {
			return ShutdownProbeCounters{}, err
		}

		return ShutdownProbeCounters{}, fmt.Errorf(
			"%w: %w", errInvalidShutdownProbe, err,
		)
	}

	if identity.instanceID != expected.InstanceID ||
		identity.vmID != expected.VMID ||
		!observation.complete() {
		return ShutdownProbeCounters{}, errInvalidShutdownProbe
	}

	return observation.counters, nil
}
