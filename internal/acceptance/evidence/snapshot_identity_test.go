package evidence

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSnapshotDigest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
	}{
		{name: "empty snapshot"},
		{name: "single record", content: "{}\n"},
		{
			name:    "multiple complete records",
			content: "{\"value\":1}\n{\"value\":2}\n",
		},
		{
			name:    "exact line endings",
			content: "{\"value\":1}\r\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snapshot := Snapshot{
				complete: []byte(tt.content),
			}

			expected := sha256.Sum256([]byte(tt.content))

			if got := snapshot.Digest(); got != expected {
				t.Fatalf("Digest() = %x, want %x", got, expected)
			}
		})
	}
}

func TestSnapshotSameSource(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	firstPath := filepath.Join(directory, "first.jsonl")
	secondPath := filepath.Join(directory, "second.jsonl")

	for _, path := range []string{firstPath, secondPath} {
		if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	first, err := ReadFinalSnapshot(firstPath)
	if err != nil {
		t.Fatal(err)
	}

	reopened, err := ReadFinalSnapshot(firstPath)
	if err != nil {
		t.Fatal(err)
	}

	second, err := ReadFinalSnapshot(secondPath)
	if err != nil {
		t.Fatal(err)
	}

	if !first.SameSource(reopened) || !reopened.SameSource(first) {
		t.Error("observations of the same file have different identities")
	}

	if first.SameSource(second) || second.SameSource(first) {
		t.Error("independent files with identical bytes have the same identity")
	}

	if first.Digest() != second.Digest() {
		t.Error("independent files with identical bytes have different digests")
	}

	var empty Snapshot

	if empty.SameSource(empty) ||
		first.SameSource(empty) ||
		empty.SameSource(first) {
		t.Error("an unavailable source must not establish file identity")
	}
}

func TestSnapshotSameSourceHardlink(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	firstPath := filepath.Join(directory, "first.jsonl")
	aliasPath := filepath.Join(directory, "alias.jsonl")

	if err := os.WriteFile(firstPath, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Link(firstPath, aliasPath); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("hardlink creation unavailable: %v", err)
		}

		t.Fatal(err)
	}

	first, err := ReadFinalSnapshot(firstPath)
	if err != nil {
		t.Fatal(err)
	}

	alias, err := ReadFinalSnapshot(aliasPath)
	if err != nil {
		t.Fatal(err)
	}

	if !first.SameSource(alias) {
		t.Fatal("hardlink alias was not recognized")
	}
}
