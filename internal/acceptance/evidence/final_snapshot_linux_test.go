package evidence

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

func TestReadFinalSnapshotNamedPipe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "evidence.fifo")

	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}

	snapshot, err := ReadFinalSnapshot(path)

	if !errors.Is(err, ErrEvidenceUnavailable) {
		t.Fatalf("error = %v, want unavailable evidence", err)
	}

	if len(snapshot.complete) != 0 {
		t.Fatal("named pipe returned final evidence")
	}
}
