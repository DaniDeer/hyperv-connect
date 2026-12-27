package host

import (
	"path/filepath"
	"strings"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/config"
)

// evidenceDestinations contains the qualified connector working
// directory and its associated evidence destinations.
//
// Validation does not reserve filesystem resources.
type evidenceDestinations struct {
	workingDirectory string
	consolePath      string
	filePath         string
}

// prepareEvidenceDestinations composes the existing evidence
// validators using validated acceptance and production settings.
//
// No partially validated result is returned on failure.
func prepareEvidenceDestinations(
	settings profile.HostProfile,
	logging config.LoggingSettings,
) (evidenceDestinations, error) {
	workingDirectory := settings.ArtifactDirectory

	if !isCleanAbsolutePath(workingDirectory) ||
		strings.ContainsRune(workingDirectory, '\x00') {
		return evidenceDestinations{}, errInvalidEvidenceWorkingDirectory
	}

	filenames := [2]string{
		settings.Evidence.ConsoleLog,
		settings.Evidence.FileLog,
	}

	for _, filename := range filenames {
		if !isLocalHostFilename(filename) {
			return evidenceDestinations{}, errInvalidEvidenceDestination
		}
	}

	if !logging.FileEnabled() {
		return evidenceDestinations{}, errFileEvidenceUnavailable
	}

	destinations := evidenceDestinations{
		workingDirectory: workingDirectory,
		consolePath: filepath.Join(
			workingDirectory,
			settings.Evidence.ConsoleLog,
		),
		filePath: filepath.Join(
			workingDirectory,
			settings.Evidence.FileLog,
		),
	}

	if err := validateManagedEvidencePath(
		destinations.workingDirectory,
		destinations.filePath,
		logging.FilePath(),
	); err != nil {
		return evidenceDestinations{}, err
	}

	if err := validateDistinctEvidenceDestinations(
		destinations.consolePath,
		destinations.filePath,
	); err != nil {
		return evidenceDestinations{}, err
	}

	for _, path := range [...]string{
		destinations.consolePath,
		destinations.filePath,
	} {
		if err := validateEvidenceDestination(path); err != nil {
			return evidenceDestinations{}, err
		}
	}

	if err := validateHostExitEvidenceDestination(destinations); err != nil {
		return evidenceDestinations{}, err
	}

	if err := validateHostReportDestinations(destinations, true); err != nil {
		return evidenceDestinations{}, err
	}

	return destinations, nil
}
