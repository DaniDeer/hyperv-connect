package evidence

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestReadFinalTextValid(t *testing.T) {
	for _, content := range []string{
		"first\nsecond\n",
		"first\r\nsecond\r\n",
	} {
		path := filepath.Join(t.TempDir(), "evidence.log")

		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}

		value, err := ReadFinalText(path, int64(len(content)))

		if err != nil || value != content {
			t.Fatalf("final text = %q, err = %v", value, err)
		}
	}
}

func TestReadFinalTextInvalidEvidence(t *testing.T) {
	tests := []struct {
		name    string
		content string
		limit   int64
		want    error
	}{
		{"empty", "", 16, ErrEmptyFinalSnapshot},
		{"incomplete", "first", 16, ErrIncompleteFinalSnapshot},
		{"partial tail", "first\nsecond", 16, ErrIncompleteFinalSnapshot},
		{"oversized", "12345678\n", 8, ErrInvalidSnapshotSize},
		{"zero limit", "first\n", 0, ErrInvalidSnapshotSize},
		{"negative limit", "first\n", -1, ErrInvalidSnapshotSize},
		{"excessive limit", "first\n", MaxSnapshotBytes + 1, ErrInvalidSnapshotSize},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "evidence.log")

			if err := os.WriteFile(path, []byte(tt.content), 0600); err != nil {
				t.Fatal(err)
			}

			value, err := ReadFinalText(path, tt.limit)

			if value != "" || !errors.Is(err, tt.want) {
				t.Fatalf("final text = %q, err = %v, want %v", value, err, tt.want)
			}
		})
	}
}

func TestReadFinalTextUnavailable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.log")

	value, err := ReadFinalText(path, 1024)

	if value != "" || !errors.Is(err, ErrEvidenceUnavailable) {
		t.Fatalf("missing evidence = %q, err = %v", value, err)
	}
}
