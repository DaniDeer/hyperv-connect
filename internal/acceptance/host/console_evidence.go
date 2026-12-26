package host

import (
	"errors"
	"os"
)

// acquireConsoleEvidence creates a fresh console evidence
// file and transfers file handle ownership to the caller.
//
// Existing evidence must never be overwritten.
func acquireConsoleEvidence(path string) (*os.File, error) {
	if err := validateEvidenceDestination(path); err != nil {
		return nil, err
	}

	// #nosec G304 G703 -- Validated operator-selected evidence destination; exclusive creation prevents overwriting.
	file, err := os.OpenFile(
		path,
		os.O_WRONLY|os.O_CREATE|os.O_EXCL,
		0o600,
	)

	if errors.Is(err, os.ErrExist) {
		return nil, errEvidenceDestinationExists
	}

	if err != nil {
		return nil, errEvidenceDestinationUnavailable
	}

	return file, nil
}
