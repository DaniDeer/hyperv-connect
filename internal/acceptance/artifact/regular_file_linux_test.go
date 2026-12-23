package artifact

import (
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestInspectRegularArtifactFileNamedPipe(t *testing.T) {
	directory := t.TempDir()

	const filename = "artifact.fifo"

	if err := unix.Mkfifo(
		filepath.Join(directory, filename),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	root := artifactFileRootFixture(t, directory)

	got, err := inspectRegularArtifactFile(root, filename)

	assertArtifactFileInspectionFailure(
		t, got, err, errInvalidArtifactFileType,
	)
}
