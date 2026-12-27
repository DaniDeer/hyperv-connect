// Package hostevidence verifies completed structured host evidence.
package hostevidence

import (
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

var errIdenticalHostEvidenceSource = errors.New(
	"host evidence: logging sinks refer to the same file",
)

// VerifiedHostEvidence contains successfully verified host evidence
// identities and observed file digests.
//
// It represents completed observations, not reserved or immutable
// filesystem resources.
type VerifiedHostEvidence struct {
	instanceID    string
	vmID          string
	runtimeCount  uint64
	consoleDigest [sha256.Size]byte
	fileDigest    [sha256.Size]byte
}

// InstanceID returns the verified host process instance identity.
func (v VerifiedHostEvidence) InstanceID() string {
	return v.instanceID
}

// VMID returns the verified virtual machine identity.
func (v VerifiedHostEvidence) VMID() string {
	return v.vmID
}

// RuntimeCount returns the number of verified runtime lifecycles.
func (v VerifiedHostEvidence) RuntimeCount() uint64 {
	return v.runtimeCount
}

// ConsoleDigest returns the digest of the observed console evidence.
func (v VerifiedHostEvidence) ConsoleDigest() [sha256.Size]byte {
	return v.consoleDigest
}

// FileDigest returns the digest of the observed file evidence.
func (v VerifiedHostEvidence) FileDigest() [sha256.Size]byte {
	return v.fileDigest
}

// VerifyHostEvidence verifies both completed host logging sinks.
//
// Each sink must independently establish a valid host lifecycle,
// correlated diagnostics, and consistent flow and metric evidence.
// Both sinks must then agree on the critical event observations.
//
// Any verification failure returns the zero-value result.
func VerifyHostEvidence(
	consolePath string,
	filePath string,
) (VerifiedHostEvidence, error) {
	console, file, err := readHostEvidenceSnapshots(consolePath, filePath)
	if err != nil {
		return VerifiedHostEvidence{}, err
	}

	return verifyHostEvidenceSnapshots(console, file)
}

// readHostEvidenceSnapshots acquires each final evidence stream once.
func readHostEvidenceSnapshots(
	consolePath string,
	filePath string,
) (evidence.Snapshot, evidence.Snapshot, error) {
	console, err := evidence.ReadFinalSnapshot(consolePath)
	if err != nil {
		return evidence.Snapshot{}, evidence.Snapshot{}, fmt.Errorf(
			"host evidence: console observation: %w", err,
		)
	}

	file, err := evidence.ReadFinalSnapshot(filePath)
	if err != nil {
		return evidence.Snapshot{}, evidence.Snapshot{}, fmt.Errorf(
			"host evidence: file observation: %w", err,
		)
	}

	return console, file, nil
}

// verifyHostEvidenceSnapshots qualifies the already observed evidence.
func verifyHostEvidenceSnapshots(
	console evidence.Snapshot,
	file evidence.Snapshot,
) (VerifiedHostEvidence, error) {
	if console.SameSource(file) {
		return VerifiedHostEvidence{}, errIdenticalHostEvidenceSource
	}

	lifecycle, err := verifyObservedHostEvidence(console)
	if err != nil {
		return VerifiedHostEvidence{}, fmt.Errorf(
			"host evidence: console verification: %w", err,
		)
	}

	if _, err := verifyObservedHostEvidence(file); err != nil {
		return VerifiedHostEvidence{}, fmt.Errorf(
			"host evidence: file verification: %w", err,
		)
	}

	if err := compareHostEvidence(console, file); err != nil {
		return VerifiedHostEvidence{}, err
	}

	return VerifiedHostEvidence{
		instanceID:    lifecycle.identity.instanceID,
		vmID:          lifecycle.identity.vmID,
		runtimeCount:  lifecycle.runtimeCount,
		consoleDigest: console.Digest(),
		fileDigest:    file.Digest(),
	}, nil
}

// verifyObservedHostEvidence independently qualifies one completed
// logging sink before cross-sink equivalence is established.
func verifyObservedHostEvidence(
	snapshot evidence.Snapshot,
) (hostLifecycleEvidence, error) {
	lifecycle, err := evaluateHostLifecycle(snapshot)
	if err != nil {
		return hostLifecycleEvidence{}, err
	}

	if err := evaluateHostDiagnostics(snapshot); err != nil {
		return hostLifecycleEvidence{}, err
	}

	if err := evaluateHostFlows(snapshot); err != nil {
		return hostLifecycleEvidence{}, err
	}

	return lifecycle, nil
}
