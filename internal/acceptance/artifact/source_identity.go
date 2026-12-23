package artifact

import (
	"encoding/hex"
	"errors"
	"go/version"
	"strings"
)

var (
	errInvalidExpectedRevision = errors.New(
		"artifact verification: invalid expected source revision",
	)

	errInvalidDeclaredRevision = errors.New(
		"artifact verification: invalid declared source revision",
	)

	errUnexpectedSourceRevision = errors.New(
		"artifact verification: unexpected source revision",
	)

	errInvalidSourceTree = errors.New(
		"artifact verification: invalid declared source tree",
	)

	errUncleanBuildSource = errors.New(
		"artifact verification: build source is not clean",
	)

	errUnexpectedBuildTarget = errors.New(
		"artifact verification: unexpected build target",
	)

	errUnexpectedCGOSetting = errors.New(
		"artifact verification: unexpected CGO setting",
	)

	errInvalidBuildGoVersion = errors.New(
		"artifact verification: invalid Go build version",
	)
)

// validateDeclaredBuildIdentity validates the declared source
// identity and host build prerequisites.
//
// Successful validation does not establish artifact authenticity
// or independently verify embedded executable metadata.
func validateDeclaredBuildIdentity(
	metadata declaredBuildMetadata,
	expectedRevision string,
) error {
	if !isCompleteGitObjectID(expectedRevision) {
		return errInvalidExpectedRevision
	}

	if !isCompleteGitObjectID(metadata.sourceRevision) {
		return errInvalidDeclaredRevision
	}

	if !strings.EqualFold(
		metadata.sourceRevision,
		expectedRevision,
	) {
		return errUnexpectedSourceRevision
	}

	if !isCompleteGitObjectID(metadata.sourceTree) {
		return errInvalidSourceTree
	}

	if metadata.sourceState != "clean" {
		return errUncleanBuildSource
	}

	if metadata.target != "windows/amd64" {
		return errUnexpectedBuildTarget
	}

	if metadata.cgoEnabled != "0" {
		return errUnexpectedCGOSetting
	}

	if !version.IsValid(metadata.goVersion) {
		return errInvalidBuildGoVersion
	}

	return nil
}

// isCompleteGitObjectID validates the lexical representation
// of a complete SHA-1 Git object identifier.
//
// It does not establish that the referenced Git object exists.
func isCompleteGitObjectID(value string) bool {
	var objectID [20]byte

	if len(value) != hex.EncodedLen(len(objectID)) {
		return false
	}

	_, err := hex.Decode(objectID[:], []byte(value))

	return err == nil
}
