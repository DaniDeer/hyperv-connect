package evidence

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadFinalTextBoundaryMaximumLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "evidence.log")
	content := "first\nsecond\n"

	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	value, err := ReadFinalText(path, MaxSnapshotBytes)
	if err != nil || value != content {
		t.Fatalf("maximum limit: value = %q, err = %v", value, err)
	}
}

func TestReadFinalTextBoundaryExactSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "evidence.log")
	content := strings.Repeat("x", 4095) + "\n"

	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	value, err := ReadFinalText(path, 4096)
	if err != nil || value != content {
		t.Fatalf("exact size rejected: %v", err)
	}

	value, err = ReadFinalText(path, 4095)
	if value != "" || !errors.Is(err, ErrInvalidSnapshotSize) {
		t.Fatalf("excess size accepted: %v", err)
	}
}

func TestReadFinalTextBoundaryInvalidPath(t *testing.T) {
	value, err := ReadFinalText("relative.log", 1024)

	if value != "" || !errors.Is(err, ErrInvalidEvidencePath) {
		t.Fatalf("relative path accepted: %v", err)
	}
}

func TestReadFinalTextBoundaryDirectory(t *testing.T) {
	value, err := ReadFinalText(t.TempDir(), 1024)

	if value != "" || !errors.Is(err, ErrEvidenceUnavailable) {
		t.Fatalf("directory accepted: %v", err)
	}
}
