// Package host implements native host acceptance orchestration.
package host

import (
	"crypto/sha256"
	"errors"
	"io"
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
	compiled, _, err := loadProductionConfigurationWithDigest(path)

	return compiled, err
}

// loadProductionConfigurationWithDigest binds the compiled
// configuration to the exact bytes consumed by the decoder.
func loadProductionConfigurationWithDigest(
	path string,
) (result config.CompiledConfig, digest [sha256.Size]byte, err error) {
	expected, err := os.Stat(path)
	if err != nil || !expected.Mode().IsRegular() {
		return config.CompiledConfig{}, [sha256.Size]byte{},
			errProductionConfigurationUnavailable
	}

	file, err := os.Open(path) // #nosec G304 -- Operator-selected production configuration.
	if err != nil {
		return config.CompiledConfig{}, [sha256.Size]byte{},
			errInvalidProductionConfiguration
	}

	defer func() {
		if closeErr := file.Close(); closeErr != nil && err == nil {
			result = config.CompiledConfig{}
			digest = [sha256.Size]byte{}
			err = errInvalidProductionConfiguration
		}
	}()

	before, err := file.Stat()
	if err != nil || !sameConfigurationObservation(expected, before) {
		return config.CompiledConfig{}, [sha256.Size]byte{},
			errProductionConfigurationChanged
	}

	hasher := sha256.New()

	compiled, err := config.DecodeCompiled(
		io.TeeReader(file, hasher),
	)
	if err != nil {
		return config.CompiledConfig{}, [sha256.Size]byte{},
			errInvalidProductionConfiguration
	}

	if compiled.Assignments().Count() == 0 {
		return config.CompiledConfig{}, [sha256.Size]byte{},
			errNoAuthorizedVirtualMachines
	}

	after, err := file.Stat()
	if err != nil || !sameConfigurationObservation(before, after) {
		return config.CompiledConfig{}, [sha256.Size]byte{},
			errProductionConfigurationChanged
	}

	current, err := os.Stat(path)
	if err != nil || !sameConfigurationObservation(after, current) {
		return config.CompiledConfig{}, [sha256.Size]byte{},
			errProductionConfigurationChanged
	}

	copy(digest[:], hasher.Sum(nil))

	return compiled, digest, nil
}

func sameConfigurationObservation(first, second os.FileInfo) bool {
	return first != nil &&
		second != nil &&
		first.Mode().IsRegular() &&
		second.Mode().IsRegular() &&
		os.SameFile(first, second) &&
		first.Size() == second.Size() &&
		first.Mode() == second.Mode() &&
		first.ModTime().Equal(second.ModTime())
}
