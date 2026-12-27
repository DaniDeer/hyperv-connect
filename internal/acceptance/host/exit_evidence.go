package host

import (
	"path/filepath"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/exitevidence"
)

// validateHostExitEvidenceDestination qualifies the derived report
// destination without reserving or modifying filesystem resources.
func validateHostExitEvidenceDestination(
	destinations evidenceDestinations,
) error {
	path, err := exitevidence.ReportPath(destinations.consolePath)
	if err != nil {
		return errInvalidEvidenceDestination
	}

	if filepath.Dir(path) != destinations.workingDirectory {
		return errInvalidEvidenceDestination
	}

	if err := validateDistinctEvidenceDestinations(
		path,
		destinations.filePath,
	); err != nil {
		return err
	}

	return validateEvidenceDestination(path)
}
