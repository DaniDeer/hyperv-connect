package evidence

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSnapshotSameSourceReplacement(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	path := filepath.Join(directory, "evidence.jsonl")
	original := filepath.Join(directory, "original.jsonl")
	content := []byte("{}\n")

	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}

	first, err := ReadFinalSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(path, original); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}

	second, err := ReadFinalSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}

	if first.SameSource(second) {
		t.Fatal("replacement file inherited the original file identity")
	}

	if first.Digest() != second.Digest() {
		t.Fatal("replacement with identical bytes changed the digest")
	}

	moved, err := ReadFinalSnapshot(original)
	if err != nil {
		t.Fatal(err)
	}

	if !first.SameSource(moved) {
		t.Fatal("renaming the source changed the observed file identity")
	}
}
