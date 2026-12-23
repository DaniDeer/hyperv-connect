package host

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var (
	errInvalidEvidenceWorkingDirectory = errors.New(
		"host preflight: invalid evidence working directory",
	)

	errInvalidManagedEvidencePath = errors.New(
		"host preflight: invalid managed evidence path",
	)

	errManagedEvidencePathMismatch = errors.New(
		"host preflight: managed evidence path mismatch",
	)
)

// validateManagedEvidencePath verifies that the configured
// managed logging path matches the expected evidence destination
// when resolved against the connector working directory.
//
// Validation is lexical and does not acquire filesystem resources.
func validateManagedEvidencePath(
	workingDirectory string,
	expectedPath string,
	configuredPath string,
) error {
	if !isCleanAbsolutePath(workingDirectory) ||
		strings.ContainsRune(workingDirectory, '\x00') {
		return errInvalidEvidenceWorkingDirectory
	}

	if !isCleanAbsolutePath(expectedPath) ||
		strings.ContainsRune(expectedPath, '\x00') {
		return errInvalidEvidenceDestination
	}

	if strings.TrimSpace(configuredPath) == "" ||
		strings.ContainsRune(configuredPath, '\x00') {
		return errInvalidManagedEvidencePath
	}

	resolved := filepath.FromSlash(configuredPath)

	if filepath.IsAbs(resolved) {
		if filepath.Clean(resolved) != resolved {
			return errInvalidManagedEvidencePath
		}
	} else {
		resolved = strings.TrimPrefix(
			resolved,
			"."+string(os.PathSeparator),
		)

		if !filepath.IsLocal(resolved) ||
			resolved == "." ||
			filepath.Clean(resolved) != resolved {
			return errInvalidManagedEvidencePath
		}

		resolved = filepath.Join(
			workingDirectory,
			resolved,
		)
	}

	if resolved != expectedPath {
		return errManagedEvidencePathMismatch
	}

	return nil
}
