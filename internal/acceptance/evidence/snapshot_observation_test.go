package evidence

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestReadLiveSnapshotChangedDuringObservation(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "host.jsonl")
	original := filepath.Join(directory, "original.jsonl")

	content := []byte("first\n")

	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}

	snapshot, err := readLiveSnapshotWith(
		path,
		func(source io.Reader, size int64) (Snapshot, error) {
			observed, err := readSnapshot(source, size)
			if err != nil {
				return Snapshot{}, err
			}

			if err := os.Rename(path, original); err != nil {
				if runtime.GOOS == "windows" {
					t.Skipf("open file rename unavailable: %v", err)
				}

				t.Fatal(err)
			}

			if err := os.WriteFile(
				path,
				content,
				0o600,
			); err != nil {
				t.Fatal(err)
			}

			return observed, nil
		},
	)

	if !errors.Is(err, ErrEvidenceChanged) {
		t.Fatalf("error = %v, want %v", err, ErrEvidenceChanged)
	}

	if len(snapshot.complete) != 0 {
		t.Fatal("replaced evidence returned content")
	}
}

func TestReadLiveSnapshotTruncatedDuringObservation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host.jsonl")

	if err := os.WriteFile(
		path,
		[]byte("first\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	snapshot, err := readLiveSnapshotWith(
		path,
		func(source io.Reader, size int64) (Snapshot, error) {
			observed, err := readSnapshot(source, size)
			if err != nil {
				return Snapshot{}, err
			}

			if err := os.Truncate(path, 0); err != nil {
				t.Fatal(err)
			}

			return observed, nil
		},
	)

	if !errors.Is(err, ErrEvidenceTruncated) {
		t.Fatalf("error = %v, want %v", err, ErrEvidenceTruncated)
	}

	if len(snapshot.complete) != 0 {
		t.Fatal("truncated evidence returned content")
	}
}

func TestReadLiveSnapshotObservationFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host.jsonl")

	if err := os.WriteFile(
		path,
		[]byte("first\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	synthetic := errors.New("synthetic observation failure")

	snapshot, err := readLiveSnapshotWith(
		path,
		func(_ io.Reader, _ int64) (Snapshot, error) {
			return Snapshot{
				complete: []byte("partial"),
			}, synthetic
		},
	)

	if !errors.Is(err, synthetic) {
		t.Fatalf("error = %v, want %v", err, synthetic)
	}

	if len(snapshot.complete) != 0 {
		t.Fatal("failed observation returned partial content")
	}
}
