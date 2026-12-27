package hostevidence

import (
	"errors"
	"fmt"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

var errMissingHostEvidenceCheck = errors.New(
	"host evidence: missing additional verification",
)

// VerifyHostShutdownEvidenceWithAdditionalCheck verifies complete
// shutdown evidence and applies an additional check independently
// to both already acquired final evidence snapshots.
//
// The additional check is mandatory and runs only after successful
// generic host and shutdown evidence verification.
//
// Neither evidence source is acquired again. Any verification
// failure returns the zero-value result.
func VerifyHostShutdownEvidenceWithAdditionalCheck(
	consolePath string,
	filePath string,
	expected ShutdownExpectation,
	check func(evidence.Snapshot) error,
) (VerifiedHostShutdownEvidence, error) {
	if check == nil {
		return VerifiedHostShutdownEvidence{}, errMissingHostEvidenceCheck
	}

	return verifyHostShutdownEvidence(
		consolePath,
		filePath,
		expected,
		check,
	)
}

// verifyHostShutdownEvidence is the shared acquisition and verification
// path for standard and additional final evidence verification.
//
// A nil additional check selects the original standard verification
// contract. Non-nil checks qualify the same independently validated
// observations without acquiring either evidence source again.
func verifyHostShutdownEvidence(
	consolePath string,
	filePath string,
	expected ShutdownExpectation,
	check func(evidence.Snapshot) error,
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

	verified, err := verifyObservedShutdownEvidence(
		console,
		file,
		expected,
	)
	if err != nil {
		return VerifiedHostShutdownEvidence{}, err
	}

	if check == nil {
		return verified, nil
	}

	if err := check(console); err != nil {
		return VerifiedHostShutdownEvidence{}, fmt.Errorf(
			"host evidence: console additional verification: %w",
			err,
		)
	}

	if err := check(file); err != nil {
		return VerifiedHostShutdownEvidence{}, fmt.Errorf(
			"host evidence: file additional verification: %w",
			err,
		)
	}

	return verified, nil
}
