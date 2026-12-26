package host

import (
	"crypto/sha256"
	"errors"
	"path/filepath"
	"strings"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/config"
)

// hostPreflight contains the qualified configuration and
// evidence prerequisites for subsequent host acceptance phases.
//
// Artifact integrity and runtime resource ownership are
// established separately.
type hostPreflight struct {
	productionConfigPath string
	configuration        config.CompiledConfig
	configurationDigest  [sha256.Size]byte
	evidence             evidenceDestinations
}

// prepareHostPreflight composes qualified acceptance prerequisites
// without starting the production connector or native regressions.
//
// No partially validated result is returned on failure.
func prepareHostPreflight(
	settings profile.HostProfile,
	validateEnvironment func() error,
) (hostPreflight, error) {
	directory := settings.ArtifactDirectory

	if !isCleanAbsolutePath(directory) ||
		strings.ContainsRune(directory, '\x00') {
		return hostPreflight{}, errInvalidEvidenceWorkingDirectory
	}

	filename := settings.ProductionConfig

	if !isLocalHostFilename(filename) {
		return hostPreflight{}, errProductionConfigurationUnavailable
	}

	configPath := filepath.Join(directory, filename)

	compiled, digest, err := loadProductionConfigurationWithDigest(configPath)
	if err != nil {
		return hostPreflight{}, err
	}

	if err := validateTelemetryPrerequisites(
		compiled.Telemetry(),
	); err != nil {
		return hostPreflight{}, err
	}

	if validateEnvironment == nil {
		return hostPreflight{}, errHostEnvironmentUnavailable
	}

	if err := validateEnvironment(); err != nil {
		switch {
		case errors.Is(err, errUnsupportedHostPlatform):
			return hostPreflight{}, errUnsupportedHostPlatform

		case errors.Is(err, errHypervisorUnavailable):
			return hostPreflight{}, errHypervisorUnavailable

		case errors.Is(err, errHyperVManagementUnavailable):
			return hostPreflight{}, errHyperVManagementUnavailable

		default:
			return hostPreflight{}, errHostEnvironmentUnavailable
		}
	}

	evidence, err := prepareEvidenceDestinations(
		settings,
		compiled.Telemetry().Logging(),
	)
	if err != nil {
		return hostPreflight{}, err
	}

	return hostPreflight{
		productionConfigPath: configPath,
		configuration:        compiled,
		configurationDigest:  digest,
		evidence:             evidence,
	}, nil
}
