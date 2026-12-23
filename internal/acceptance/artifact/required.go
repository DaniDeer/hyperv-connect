package artifact

import "errors"

const (
	hostExecutableFilename       = "hyperv-connect-host.exe"
	acceptanceExecutableFilename = "hyperv-connect-acceptance.exe"
	hostRegressionFilename       = "hyperv-connect-host.test.exe"
	gatewayRegressionFilename    = "hyperv-connect-gateway.test.exe"
	dependencyRegressionFilename = "hyperv-connect-dependencylog.test.exe"
	buildMetadataFilename        = "build-info.txt"
)

var errRequiredArtifactMissing = errors.New(
	"artifact verification: required artifact missing",
)

// validateRequiredHostArtifacts verifies that a validated
// manifest includes every required native host artifact.
//
// Required filenames must use their canonical spelling.
// Additional validated manifest entries are permitted.
//
// Validation does not modify the supplied manifest.
func validateRequiredHostArtifacts(entries []manifestEntry) error {
	required := [...]string{
		hostExecutableFilename,
		acceptanceExecutableFilename,
		hostRegressionFilename,
		gatewayRegressionFilename,
		dependencyRegressionFilename,
		buildMetadataFilename,
	}

	available := make(map[string]struct{}, len(entries))

	for _, entry := range entries {
		available[entry.filename] = struct{}{}
	}

	for _, filename := range required {
		if _, exists := available[filename]; !exists {
			return errRequiredArtifactMissing
		}
	}

	return nil
}
