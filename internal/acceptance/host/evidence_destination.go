package host

import (
	"errors"
	"os"
)

var (
	errInvalidEvidenceDestination = errors.New(
		"host preflight: invalid evidence destination",
	)

	errEvidenceParentUnavailable = errors.New(
		"host preflight: evidence parent directory unavailable",
	)

	errEvidenceDestinationExists = errors.New(
		"host preflight: evidence destination already exists",
	)

	errEvidenceDestinationUnavailable = errors.New(
		"host preflight: evidence destination unavailable",
	)
)

// validateEvidenceDestination checks an absolute, normalized
// evidence destination without acquiring or modifying resources.
//
// Successful validation does not reserve the destination.
func validateEvidenceDestination(path string) error {
	if !isCleanAbsolutePath(path) {
		return errInvalidEvidenceDestination
	}

	_, err := statEvidenceParent(path)
	if err != nil {
		return err
	}

	_, err = os.Lstat(path)

	switch {
	case err == nil:
		return errEvidenceDestinationExists

	case errors.Is(err, os.ErrNotExist):
		return nil

	default:
		return errEvidenceDestinationUnavailable
	}
}
