package artifact

import (
	"errors"
	"runtime/debug"
	"strings"
)

const executableModulePath = "github.com/DaniDeer/hyperv-connect"

var (
	errInvalidEmbeddedBuildIdentity = errors.New(
		"artifact verification: invalid embedded build identity",
	)

	errUnexpectedEmbeddedModule = errors.New(
		"artifact verification: unexpected embedded module",
	)

	errUnexpectedEmbeddedGoVersion = errors.New(
		"artifact verification: unexpected embedded Go version",
	)

	errDuplicateEmbeddedBuildSetting = errors.New(
		"artifact verification: duplicate embedded build setting",
	)

	errMissingEmbeddedBuildSetting = errors.New(
		"artifact verification: required embedded build setting missing",
	)

	errUnexpectedEmbeddedBuildSetting = errors.New(
		"artifact verification: unexpected embedded build setting",
	)

	errInvalidEmbeddedSourceRevision = errors.New(
		"artifact verification: invalid embedded source revision",
	)

	errUnexpectedEmbeddedSourceRevision = errors.New(
		"artifact verification: unexpected embedded source revision",
	)

	errUncleanEmbeddedBuildSource = errors.New(
		"artifact verification: embedded build source is not clean",
	)
)

// validateExecutableBuildIdentity validates the consistency
// of embedded and declared host build metadata.
//
// Executable role association is validated separately.
// Successful validation does not establish publisher authenticity.
func validateExecutableBuildIdentity(
	metadata *debug.BuildInfo,
	declared declaredBuildMetadata,
	expectedRevision string,
) error {
	if metadata == nil {
		return errInvalidEmbeddedBuildIdentity
	}

	if err := validateDeclaredBuildIdentity(
		declared,
		expectedRevision,
	); err != nil {
		return err
	}

	if metadata.Main.Path != executableModulePath ||
		metadata.Main.Replace != nil {
		return errUnexpectedEmbeddedModule
	}

	if metadata.GoVersion != declared.goVersion {
		return errUnexpectedEmbeddedGoVersion
	}

	settings, err := collectEmbeddedBuildSettings(
		metadata.Settings,
	)
	if err != nil {
		return err
	}

	if err := validateRequiredEmbeddedBuildSettings(
		settings,
	); err != nil {
		return err
	}

	return validateEmbeddedSourceIdentity(
		settings,
		expectedRevision,
	)
}

// collectEmbeddedBuildSettings indexes build settings without
// accepting ambiguous duplicate declarations.
func collectEmbeddedBuildSettings(
	declarations []debug.BuildSetting,
) (map[string]string, error) {
	settings := make(
		map[string]string,
		len(declarations),
	)

	for _, declaration := range declarations {
		if _, exists := settings[declaration.Key]; exists {
			return nil, errDuplicateEmbeddedBuildSetting
		}

		settings[declaration.Key] = declaration.Value
	}

	return settings, nil
}

// validateRequiredEmbeddedBuildSettings validates the
// operational requirements of the host acceptance artifacts.
func validateRequiredEmbeddedBuildSettings(
	settings map[string]string,
) error {
	required := [...]struct {
		key   string
		value string
	}{
		{key: "-buildmode", value: "exe"},
		{key: "-trimpath", value: "true"},
		{key: "GOOS", value: "windows"},
		{key: "GOARCH", value: "amd64"},
		{key: "CGO_ENABLED", value: "0"},
		{key: "vcs", value: "git"},
	}

	for _, requirement := range required {
		value, exists := settings[requirement.key]
		if !exists {
			return errMissingEmbeddedBuildSetting
		}

		if value != requirement.value {
			return errUnexpectedEmbeddedBuildSetting
		}
	}

	return nil
}

// validateEmbeddedSourceIdentity validates the independently
// embedded revision and clean-source declaration.
func validateEmbeddedSourceIdentity(
	settings map[string]string,
	expectedRevision string,
) error {
	revision, exists := settings["vcs.revision"]
	if !exists {
		return errMissingEmbeddedBuildSetting
	}

	if !isCompleteGitObjectID(revision) {
		return errInvalidEmbeddedSourceRevision
	}

	if !strings.EqualFold(revision, expectedRevision) {
		return errUnexpectedEmbeddedSourceRevision
	}

	modified, exists := settings["vcs.modified"]
	if !exists {
		return errMissingEmbeddedBuildSetting
	}

	if modified != "false" {
		return errUncleanEmbeddedBuildSource
	}

	return nil
}
