package host

import (
	"path/filepath"
	"strings"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/exitevidence"
)

// validateHostReportDestinations validates the canonical TAP report
// destinations without acquiring or modifying filesystem resources.
//
// All report destinations must be fresh before native regression
// execution. After successful regression publication, the offline
// context and final acceptance report must remain fresh.
//
// Path collision checks remain mandatory in both phases.
//
// Allowing an existing regression report does not establish its
// validity or provenance. The acceptance orchestrator owns that
// qualification through successful report publication.
func validateHostReportDestinations(
	destinations evidenceDestinations,
	requireFreshRegression bool,
) error {
	directory := destinations.workingDirectory

	if !isCleanAbsolutePath(directory) ||
		strings.ContainsRune(directory, '\x00') {
		return errInvalidEvidenceWorkingDirectory
	}

	exitPath, err := exitevidence.ReportPath(
		destinations.consolePath,
	)
	if err != nil {
		return errInvalidEvidenceDestination
	}

	evidencePaths := [...]string{
		destinations.consolePath,
		destinations.filePath,
		exitPath,
	}

	for _, path := range evidencePaths {
		if !isCleanAbsolutePath(path) ||
			filepath.Dir(path) != directory ||
			strings.ContainsRune(path, '\x00') {
			return errInvalidEvidenceDestination
		}
	}

	regressionPath := filepath.Join(
		directory,
		hostRegressionReportFilename,
	)

	acceptancePath := filepath.Join(
		directory,
		hostAcceptanceReportFilename,
	)

	contextPath := filepath.Join(directory, hostOfflineContextFilename)

	for _, reportPath := range [...]string{
		regressionPath,
		acceptancePath,
		contextPath,
	} {
		for _, evidencePath := range evidencePaths {
			if err := validateDistinctEvidenceDestinations(
				reportPath,
				evidencePath,
			); err != nil {
				return err
			}
		}
	}

	if requireFreshRegression {
		if err := validateEvidenceDestination(regressionPath); err != nil {
			return err
		}
	}

	if err := validateEvidenceDestination(contextPath); err != nil {
		return err
	}

	return validateEvidenceDestination(acceptancePath)
}
