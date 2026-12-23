package artifact

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestAcquireRegularArtifactFileNamedPipeSubstitution(t *testing.T) {
	directory := t.TempDir()

	const filename = "artifact.exe"

	path := writeArtifactFileFixture(
		t, directory, filename, "regular artifact",
	)

	root := artifactFileRootFixture(t, directory)

	var opened *os.File

	got, err := acquireRegularArtifactFile(
		root,
		filename,
		func(actualRoot *os.Root, name string) (*os.File, error) {
			if err := os.Rename(
				path,
				filepath.Join(directory, "original.exe"),
			); err != nil {
				t.Fatal(err)
			}

			if err := unix.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}

			var err error

			opened, err = openArtifactReadOnly(actualRoot, name)

			return opened, err
		},
	)

	assertArtifactAcquisitionFailure(
		t, got, err, errArtifactFileChanged,
	)

	assertAcquisitionHandleClosed(t, opened)
}
