package host

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestValidateEvidenceDestinationFresh(t *testing.T) {
	tests := []struct {
		name     string
		filename string
	}{
		{
			name:     "console_evidence",
			filename: "host-acceptance.log",
		},
		{
			name:     "managed_file_evidence",
			filename: "host-managed.jsonl",
		},
		{
			name:     "filename_with_spaces",
			filename: "host evidence.jsonl",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			path := filepath.Join(directory, test.filename)

			if err := validateEvidenceDestination(path); err != nil {
				t.Fatalf("validateEvidenceDestination() failed: %v", err)
			}

			entries, err := os.ReadDir(directory)
			if err != nil {
				t.Fatalf("ReadDir() failed: %v", err)
			}

			if len(entries) != 0 {
				t.Fatal("validation created unexpected filesystem entries")
			}
		})
	}
}

func TestValidateEvidenceDestinationInvalidPath(t *testing.T) {
	directory := t.TempDir()

	tests := []struct {
		name string
		path string
	}{
		{
			name: "empty_path",
		},
		{
			name: "relative_path",
			path: "host-managed.jsonl",
		},
		{
			name: "unnormalized_absolute_path",
			path: directory + string(os.PathSeparator) +
				"." + string(os.PathSeparator) +
				"host-managed.jsonl",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateEvidenceDestination(test.path)

			assertEvidenceDestinationError(
				t,
				err,
				errInvalidEvidenceDestination,
			)
		})
	}
}

func TestValidateEvidenceDestinationUnavailableParent(t *testing.T) {
	directory := t.TempDir()

	file, err := os.CreateTemp(directory, "parent-file-*")
	if err != nil {
		t.Fatalf("CreateTemp() failed: %v", err)
	}

	if err := file.Close(); err != nil {
		t.Fatalf("Close() failed: %v", err)
	}

	tests := []struct {
		name   string
		parent string
	}{
		{
			name:   "missing_parent",
			parent: filepath.Join(directory, "missing-directory"),
		},
		{
			name:   "regular_file_as_parent",
			parent: file.Name(),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(test.parent, "host-managed.jsonl")

			err := validateEvidenceDestination(path)

			assertEvidenceDestinationError(
				t,
				err,
				errEvidenceParentUnavailable,
			)
		})
	}
}

func TestValidateEvidenceDestinationExistingFile(t *testing.T) {
	directory := t.TempDir()

	file, err := os.CreateTemp(directory, "existing-evidence-*")
	if err != nil {
		t.Fatalf("CreateTemp() failed: %v", err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			t.Errorf("Close() failed: %v", err)
		}
	}()

	const original = "existing acceptance evidence\n"

	if _, err := file.WriteString(original); err != nil {
		t.Fatalf("WriteString() failed: %v", err)
	}

	err = validateEvidenceDestination(file.Name())

	assertEvidenceDestinationError(
		t,
		err,
		errEvidenceDestinationExists,
	)

	info, err := file.Stat()
	if err != nil {
		t.Fatalf("Stat() failed: %v", err)
	}

	if info.Size() != int64(len(original)) {
		t.Fatal("existing evidence size changed")
	}

	content := make([]byte, len(original))

	if _, err := file.ReadAt(content, 0); err != nil {
		t.Fatalf("ReadAt() failed: %v", err)
	}

	if string(content) != original {
		t.Fatal("existing evidence content changed")
	}
}

func TestValidateEvidenceDestinationExistingDirectory(t *testing.T) {
	path := t.TempDir()

	err := validateEvidenceDestination(path)

	assertEvidenceDestinationError(
		t,
		err,
		errEvidenceDestinationExists,
	)

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat() failed: %v", err)
	}

	if !info.IsDir() {
		t.Fatal("existing evidence directory changed")
	}
}

func TestValidateEvidenceDestinationSymbolicLink(t *testing.T) {
	tests := []struct {
		name           string
		existingTarget bool
	}{
		{
			name:           "existing_target",
			existingTarget: true,
		},
		{
			name: "missing_target",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			target := filepath.Join(directory, "target.jsonl")
			path := filepath.Join(directory, "evidence.jsonl")

			if test.existingTarget {
				file, err := os.CreateTemp(directory, "target-*")
				if err != nil {
					t.Fatalf("CreateTemp() failed: %v", err)
				}

				target = file.Name()

				if err := file.Close(); err != nil {
					t.Fatalf("Close() failed: %v", err)
				}
			}

			if err := os.Symlink(target, path); err != nil {
				if runtime.GOOS == "windows" {
					t.Skipf("symbolic link creation unavailable: %v", err)
				}

				t.Fatalf("Symlink() failed: %v", err)
			}

			err := validateEvidenceDestination(path)

			assertEvidenceDestinationError(
				t,
				err,
				errEvidenceDestinationExists,
			)

			info, err := os.Lstat(path)
			if err != nil {
				t.Fatalf("Lstat() failed: %v", err)
			}

			if info.Mode()&os.ModeSymlink == 0 {
				t.Fatal("existing symbolic link changed")
			}

			if !test.existingTarget {
				if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("validation created or modified missing link target")
				}
			}
		})
	}
}

func assertEvidenceDestinationError(
	t *testing.T,
	got error,
	want error,
) {
	t.Helper()

	if !errors.Is(got, want) {
		t.Fatalf(
			"validateEvidenceDestination() error = %v, want %v",
			got,
			want,
		)
	}

	if got.Error() != want.Error() {
		t.Error("noncanonical evidence destination diagnostics")
	}
}
