package host

import (
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/exitevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/hostevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var errInvalidOfflineHostEvidence = errors.New(
	"invalid offline host acceptance evidence",
)

// VerifiedOfflineHostEvidence contains independently qualified
// final host evidence and its correlated guest completion receipt.
type VerifiedOfflineHostEvidence struct {
	verified   hostevidence.VerifiedHostShutdownEvidence
	completion receipt.Receipt
}

// HostEvidence returns the independently verified host observations.
func (v VerifiedOfflineHostEvidence) HostEvidence() hostevidence.VerifiedHostEvidence {
	return v.verified.HostEvidence()
}

// Completion returns the guest completion accepted by the host.
func (v VerifiedOfflineHostEvidence) Completion() receipt.Receipt {
	return v.completion
}

func validOfflineHostEvidenceDirectory(directory string) bool {
	return filepath.IsAbs(directory) &&
		filepath.Clean(directory) == directory &&
		strings.IndexFunc(directory, unicode.IsControl) == -1
}

func offlineHostEvidenceFailure(stage string, cause error) error {
	return errors.Join(
		errInvalidOfflineHostEvidence,
		fmt.Errorf("%s: %w", stage, cause),
	)
}

func correlateOfflineHostEvidence(
	verified hostevidence.VerifiedHostShutdownEvidence,
	value hostOfflineContext,
) error {
	observed := verified.HostEvidence()
	consoleDigest := observed.ConsoleDigest()

	if observed.FileDigest() != value.fileDigest ||
		hex.EncodeToString(consoleDigest[:]) != value.stopped.ConsoleSHA256 {
		return errInvalidOfflineHostEvidence
	}

	return verified.CorrelateGuestCounters(
		value.accepted.Counters,
	)
}

func replayOfflineHostEvidence(
	directory string,
	value hostOfflineContext,
) (hostevidence.VerifiedHostShutdownEvidence, error) {
	verify, err := newHostShutdownModeVerifier(
		value.mode,
		value.capacity,
	)
	if err != nil {
		return hostevidence.VerifiedHostShutdownEvidence{},
			offlineHostEvidenceFailure("verification mode", err)
	}

	consolePath := filepath.Join(directory, value.consoleLog)

	verified, err := verify(
		consolePath,
		filepath.Join(directory, value.fileLog),
		value.shutdown,
	)
	if err != nil {
		return hostevidence.VerifiedHostShutdownEvidence{},
			offlineHostEvidenceFailure("host logging evidence", err)
	}

	if err := correlateOfflineHostEvidence(
		verified,
		value,
	); err != nil {
		return hostevidence.VerifiedHostShutdownEvidence{},
			offlineHostEvidenceFailure("host evidence correlation", err)
	}

	if err := exitevidence.Verify(
		consolePath,
		verified.HostEvidence().ConsoleDigest(),
	); err != nil {
		return hostevidence.VerifiedHostShutdownEvidence{},
			offlineHostEvidenceFailure("host exit evidence", err)
	}

	return verified, nil
}

// VerifyOfflineEvidence independently verifies completed host evidence
// against the retained acceptance observations.
//
// Capacity mode additionally replays the qualified capacity contract
// against the same final logging snapshots.
//
// Verification does not publish or modify evidence. Any failure
// returns the zero-value result.
func VerifyOfflineEvidence(
	directory string,
	mode profile.Mode,
) (VerifiedOfflineHostEvidence, error) {
	if !validOfflineHostEvidenceDirectory(directory) ||
		(mode != profile.ModeStandard && mode != profile.ModeCapacity) {
		return VerifiedOfflineHostEvidence{}, errInvalidOfflineHostEvidence
	}

	value, err := readHostOfflineContext(
		filepath.Join(directory, hostOfflineContextFilename),
	)
	if err != nil {
		return VerifiedOfflineHostEvidence{},
			offlineHostEvidenceFailure("host qualification context", err)
	}

	if value.mode != mode {
		return VerifiedOfflineHostEvidence{}, errInvalidOfflineHostEvidence
	}

	verified, err := replayOfflineHostEvidence(directory, value)
	if err != nil {
		return VerifiedOfflineHostEvidence{}, err
	}

	return VerifiedOfflineHostEvidence{
		verified:   verified,
		completion: value.accepted,
	}, nil
}
