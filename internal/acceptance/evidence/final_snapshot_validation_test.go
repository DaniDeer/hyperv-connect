package evidence

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type finalEvidenceFailingReader struct{}

func (finalEvidenceFailingReader) Read([]byte) (int, error) {
	return 0, errors.New("synthetic read failure")
}

func TestReadFinalSnapshotReadFailure(t *testing.T) {
	snapshot, err := readFinalSnapshot(
		finalEvidenceFailingReader{},
		3,
	)

	if !errors.Is(err, ErrEvidenceReadFailed) {
		t.Fatalf("error = %v, want evidence read failure", err)
	}

	if len(snapshot.complete) != 0 {
		t.Fatal("failed read returned evidence")
	}
}

func TestReadFinalSnapshotInvalidReader(t *testing.T) {
	snapshot, err := readFinalSnapshot(nil, 3)

	if !errors.Is(err, ErrEvidenceReadFailed) {
		t.Fatalf("error = %v, want evidence read failure", err)
	}

	if len(snapshot.complete) != 0 {
		t.Fatal("invalid reader returned evidence")
	}
}

func TestReadFinalSnapshotInvalidObserver(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host.jsonl")

	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	snapshot, err := readFinalSnapshotWith(path, nil)

	if !errors.Is(err, ErrEvidenceReadFailed) {
		t.Fatalf("error = %v, want evidence read failure", err)
	}

	if len(snapshot.complete) != 0 {
		t.Fatal("invalid observer returned evidence")
	}
}
