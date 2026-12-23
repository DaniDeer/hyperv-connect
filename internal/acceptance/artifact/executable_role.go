package artifact

import (
	"errors"
	"runtime/debug"
)

var (
	errUnknownExecutableRole = errors.New(
		"artifact verification: unknown executable role",
	)

	errUnexpectedExecutablePackage = errors.New(
		"artifact verification: unexpected executable package",
	)
)

// validateExecutableRole validates the association between
// a canonical artifact filename and its embedded package path.
//
// The production host and host regression executable share
// the same embedded package path. This validation cannot
// independently distinguish those two executable roles.
func validateExecutableRole(
	filename string,
	metadata *debug.BuildInfo,
) error {
	expectedPackage, err := expectedExecutablePackage(filename)
	if err != nil {
		return err
	}

	if metadata == nil {
		return errInvalidEmbeddedBuildIdentity
	}

	if metadata.Path != expectedPackage {
		return errUnexpectedExecutablePackage
	}

	return nil
}

// expectedExecutablePackage returns the canonical package
// path associated with a required host executable.
func expectedExecutablePackage(
	filename string,
) (string, error) {
	switch filename {
	case hostExecutableFilename, hostRegressionFilename:
		return executableModulePath + "/cmd/host", nil

	case acceptanceExecutableFilename:
		return executableModulePath + "/cmd/acceptance", nil

	case gatewayRegressionFilename:
		return executableModulePath + "/internal/gateway.test", nil

	case dependencyRegressionFilename:
		return executableModulePath + "/internal/dependencylog.test", nil

	default:
		return "", errUnknownExecutableRole
	}
}
