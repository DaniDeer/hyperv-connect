package host

import (
	"os"
	"path/filepath"
	"strings"
)

// isCleanAbsolutePath verifies the lexical absolute and
// normalized path representation.
//
// Additional path restrictions remain owned by the caller.
func isCleanAbsolutePath(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path
}

// isLocalHostFilename verifies the structural requirements
// of a single local filename within the host artifact directory.
//
// Acceptance profile validation remains independently owned
// by the profile package.
func isLocalHostFilename(filename string) bool {
	return filepath.IsLocal(filename) &&
		filepath.Base(filename) == filename &&
		filename != "." &&
		strings.TrimSpace(filename) != "" &&
		!strings.ContainsRune(filename, '\x00')
}

// statEvidenceParent observes the parent directory of an
// evidence destination without modifying filesystem resources.
func statEvidenceParent(path string) (os.FileInfo, error) {
	parent, err := os.Stat(filepath.Dir(path))
	if err != nil || !parent.IsDir() {
		return nil, errEvidenceParentUnavailable
	}

	return parent, nil
}
