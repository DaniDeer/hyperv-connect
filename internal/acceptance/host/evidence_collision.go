package host

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var errEvidenceDestinationCollision = errors.New(
	"host preflight: conflicting evidence destinations",
)

// validateDistinctEvidenceDestinations rejects conflicting
// console and managed file evidence destinations.
//
// Directory identity is evaluated independently of its
// lexical path representation.
//
// Filename comparison is conservatively case-insensitive.
// Validation does not reserve either evidence destination.
func validateDistinctEvidenceDestinations(
	consolePath string,
	filePath string,
) error {
	paths := [2]string{
		consolePath,
		filePath,
	}

	var parents [2]os.FileInfo

	for i, path := range paths {
		if !isCleanAbsolutePath(path) ||
			strings.ContainsRune(path, '\x00') {
			return errInvalidEvidenceDestination
		}

		parent, err := statEvidenceParent(path)
		if err != nil {
			return err
		}

		parents[i] = parent
	}

	if os.SameFile(parents[0], parents[1]) &&
		strings.EqualFold(
			filepath.Base(consolePath),
			filepath.Base(filePath),
		) {
		return errEvidenceDestinationCollision
	}

	return nil
}
