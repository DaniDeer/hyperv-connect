//go:build !linux

package artifact

import "os"

// openArtifactReadOnly acquires a read-only artifact
// through the directory-bound filesystem root.
func openArtifactReadOnly(
	root *os.Root,
	filename string,
) (*os.File, error) {
	return root.Open(filename)
}
