package host

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAcquireConsoleEvidenceValid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host-console.log")

	file, err := acquireConsoleEvidence(path)
	if err != nil {
		t.Fatalf("acquireConsoleEvidence() failed: %v", err)
	}

	if file == nil {
		t.Fatal("missing acquired evidence handle")
	}

	if file.Name() != path {
		t.Error("unexpected evidence destination")
	}

	const content = "host.started\nhost.waiting\n"

	if _, err := file.WriteString(content); err != nil {
		_ = file.Close()
		t.Fatalf("write console evidence: %v", err)
	}

	if err := file.Close(); err != nil {
		t.Fatalf("release console evidence: %v", err)
	}

	actual, err := os.ReadFile(path) // #nosec G304 -- Test-owned temporary evidence path.
	if err != nil {
		t.Fatal(err)
	}

	if string(actual) != content {
		t.Errorf("unexpected console evidence content: %q", actual)
	}
}

func TestAcquireConsoleEvidenceExisting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host-console.log")

	const original = "previous acceptance evidence\n"

	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}

	file, err := acquireConsoleEvidence(path)

	if !errors.Is(err, errEvidenceDestinationExists) {
		t.Errorf("acquireConsoleEvidence() error = %v, want existing destination", err)
	}

	if file != nil {
		_ = file.Close()
		t.Error("existing evidence was acquired")
	}

	actual, err := os.ReadFile(path) // #nosec G304 -- Test-owned temporary evidence path.
	if err != nil {
		t.Fatal(err)
	}

	if string(actual) != original {
		t.Error("existing evidence was modified")
	}
}

func TestAcquireConsoleEvidenceInvalid(t *testing.T) {
	directory := t.TempDir()

	tests := []struct {
		name string
		path string
		want error
	}{
		{
			name: "empty path",
			want: errInvalidEvidenceDestination,
		},
		{
			name: "relative path",
			path: "console.log",
			want: errInvalidEvidenceDestination,
		},
		{
			name: "unnormalized path",
			path: directory + string(os.PathSeparator) +
				"." + string(os.PathSeparator) + "console.log",
			want: errInvalidEvidenceDestination,
		},
		{
			name: "missing parent",
			path: filepath.Join(directory, "missing", "console.log"),
			want: errEvidenceParentUnavailable,
		},
		{
			name: "existing directory",
			path: directory,
			want: errEvidenceDestinationExists,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			file, err := acquireConsoleEvidence(test.path)

			if !errors.Is(err, test.want) {
				t.Errorf(
					"acquireConsoleEvidence() error = %v, want %v",
					err,
					test.want,
				)
			}

			if file != nil {
				_ = file.Close()
				t.Error("invalid evidence destination was acquired")
			}
		})
	}
}

func TestAcquireConsoleEvidenceConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host-console.log")

	type acquisition struct {
		file *os.File
		err  error
	}

	const attempts = 8

	results := make(chan acquisition, attempts)

	for range attempts {
		go func() {
			file, err := acquireConsoleEvidence(path)

			results <- acquisition{
				file: file,
				err:  err,
			}
		}()
	}

	successful := 0

	for range attempts {
		result := <-results

		if result.err == nil {
			successful++

			if result.file == nil {
				t.Error("successful acquisition returned no handle")
			}
		} else if !errors.Is(
			result.err,
			errEvidenceDestinationExists,
		) {
			t.Errorf("unexpected competing acquisition error: %v", result.err)
		}

		if result.file != nil {
			if err := result.file.Close(); err != nil {
				t.Errorf("release acquired file: %v", err)
			}
		}
	}

	if successful != 1 {
		t.Errorf("successful evidence acquisitions = %d, want 1", successful)
	}
}
