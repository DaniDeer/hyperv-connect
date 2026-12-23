package artifact

import (
	"errors"
	"os"
)

var (
	errInvalidArtifactFilename = errors.New(
		"artifact verification: invalid artifact filename",
	)

	errArtifactFileUnavailable = errors.New(
		"artifact verification: artifact file unavailable",
	)

	errInvalidArtifactFileType = errors.New(
		"artifact verification: invalid artifact file type",
	)
)

// inspectRegularArtifactFile inspects a local artifact
// without opening it or following a final symbolic link.
//
// Successful inspection returns the observed file identity
// for subsequent acquisition checks.
//
// Inspection does not reserve the artifact or prevent
// subsequent filesystem changes.
func inspectRegularArtifactFile(
	root *os.Root,
	filename string,
) (os.FileInfo, error) {
	if !isValidArtifactFilename(filename) {
		return nil, errInvalidArtifactFilename
	}

	if root == nil {
		return nil, errArtifactFileUnavailable
	}

	info, err := root.Lstat(filename)
	if err != nil {
		return nil, errArtifactFileUnavailable
	}

	if !info.Mode().IsRegular() {
		return nil, errInvalidArtifactFileType
	}

	return info, nil
}
