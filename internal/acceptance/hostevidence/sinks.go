package hostevidence

import (
	"crypto/sha256"
	"errors"
	"strings"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

var errMismatchedHostEvidence = errors.New(
	"host evidence: logging sink mismatch",
)

// compareHostEvidence compares the multiplicity and content of
// critical records from independently observed logging sinks.
//
// Only top-level timestamps are excluded from the record digests.
// Record ordering is not significant for sink equivalence.
//
// All records are structurally validated, including records that
// do not contribute to the critical event comparison.
func compareHostEvidence(
	console evidence.Snapshot,
	file evidence.Snapshot,
) error {
	signatures := make(map[[sha256.Size]byte]uint64)

	consoleIdentity, err := visitHostRecords(
		console,
		func(record hostRecord) error {
			if !isCriticalHostRecord(record) {
				return nil
			}

			digest, err := record.record.DigestWithout("time")
			if err != nil {
				return err
			}

			signatures[digest]++

			return nil
		},
	)
	if err != nil {
		return err
	}

	if len(signatures) == 0 {
		return errMismatchedHostEvidence
	}

	fileIdentity, err := visitHostRecords(
		file,
		func(record hostRecord) error {
			if !isCriticalHostRecord(record) {
				return nil
			}

			digest, err := record.record.DigestWithout("time")
			if err != nil {
				return err
			}

			count := signatures[digest]

			switch count {
			case 0:
				return errMismatchedHostEvidence

			case 1:
				delete(signatures, digest)

			default:
				signatures[digest] = count - 1
			}

			return nil
		},
	)
	if err != nil {
		return err
	}

	if consoleIdentity != fileIdentity || len(signatures) != 0 {
		return errMismatchedHostEvidence
	}

	return nil
}

// isCriticalHostRecord preserves the established logging sink
// comparison scope independently of the lifecycle evaluator.
func isCriticalHostRecord(record hostRecord) bool {
	if record.level == "DEBUG" {
		return false
	}

	if record.message == "dependency.diagnostic" {
		return record.level == "ERROR"
	}

	category, _, found := strings.Cut(record.message, ".")
	if !found {
		return false
	}

	switch category {
	case "host",
		"vm",
		"runtime",
		"network",
		"service",
		"dns",
		"flow",
		"metrics":
		return true

	default:
		return false
	}
}
