package artifact

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var (
	errInvalidArtifactDirectory = errors.New(
		"artifact verification: invalid artifact directory",
	)

	errArtifactDirectoryUnavailable = errors.New(
		"artifact verification: artifact directory unavailable",
	)
)

// openArtifactDirectory acquires a filesystem root for
// the operator-selected artifact directory.
//
// The supplied directory must be absolute and normalized.
//
// Successful acquisition transfers root ownership to
// the caller, which must close the root.
func openArtifactDirectory(path string) (*os.Root, error) {
	if !filepath.IsAbs(path) ||
		filepath.Clean(path) != path ||
		strings.ContainsRune(path, '\x00') {
		return nil, errInvalidArtifactDirectory
	}

	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, errArtifactDirectoryUnavailable
	}

	return root, nil
}
