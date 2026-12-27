package evidence

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

func TestReadLiveSnapshotNamedPipe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "evidence.fifo")

	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}

	snapshot, err := ReadLiveSnapshot(path)

	if !errors.Is(err, ErrEvidenceUnavailable) {
		t.Errorf("error = %v, want %v", err, ErrEvidenceUnavailable)
	}

	if len(snapshot.complete) != 0 {
		t.Fatal("named pipe returned evidence")
	}
}
