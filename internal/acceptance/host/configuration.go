// Package host implements native host acceptance orchestration.
package host

import (
	"errors"
	"os"

	"github.com/DaniDeer/hyperv-connect/internal/config"
)

var (
	errProductionConfigurationUnavailable = errors.New(
		"host preflight: production configuration unavailable",
	)

	errInvalidProductionConfiguration = errors.New(
		"host preflight: invalid production configuration",
	)

	errNoAuthorizedVirtualMachines = errors.New(
		"host preflight: no authorized virtual machines",
	)
)

// loadProductionConfiguration validates the existing production
// configuration and its host acceptance execution prerequisites.
func loadProductionConfiguration(
	path string,
) (config.CompiledConfig, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return config.CompiledConfig{}, errProductionConfigurationUnavailable
	}

	compiled, err := config.LoadCompiled(path)
	if err != nil {
		return config.CompiledConfig{}, errInvalidProductionConfiguration
	}

	if compiled.Assignments().Count() == 0 {
		return config.CompiledConfig{}, errNoAuthorizedVirtualMachines
	}

	return compiled, nil
}
