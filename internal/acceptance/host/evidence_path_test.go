package host

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestValidateManagedEvidencePathValid(t *testing.T) {
	directory := t.TempDir()
	filename := "host-managed.jsonl"
	expected := filepath.Join(directory, filename)

	tests := []struct {
		name       string
		expected   string
		configured string
	}{
		{
			name:       "relative_filename",
			expected:   expected,
			configured: filename,
		},
		{
			name:       "explicit_relative_filename",
			expected:   expected,
			configured: "." + string(os.PathSeparator) + filename,
		},
		{
			name:       "absolute_filename",
			expected:   expected,
			configured: expected,
		},
		{
			name:       "filename_with_spaces",
			expected:   filepath.Join(directory, "managed evidence.jsonl"),
			configured: "managed evidence.jsonl",
		},
		{
			name:       "relative_subdirectory",
			expected:   filepath.Join(directory, "evidence", filename),
			configured: filepath.Join("evidence", filename),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateManagedEvidencePath(
				directory,
				test.expected,
				test.configured,
			)

			if err != nil {
				t.Fatalf("validateManagedEvidencePath() failed: %v", err)
			}
		})
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatalf("ReadDir() failed: %v", err)
	}

	if len(entries) != 0 {
		t.Fatal("path association created filesystem entries")
	}
}

func TestValidateManagedEvidencePathInvalid(t *testing.T) {
	directory := t.TempDir()
	filename := "host-managed.jsonl"
	expected := filepath.Join(directory, filename)
	separator := string(os.PathSeparator)

	tests := []struct {
		name       string
		working    string
		expected   string
		configured string
		want       error
	}{
		{
			name:       "empty_working_directory",
			expected:   expected,
			configured: filename,
			want:       errInvalidEvidenceWorkingDirectory,
		},
		{
			name:       "relative_working_directory",
			working:    "artifacts",
			expected:   expected,
			configured: filename,
			want:       errInvalidEvidenceWorkingDirectory,
		},
		{
			name:       "unnormalized_working_directory",
			working:    directory + separator + ".",
			expected:   expected,
			configured: filename,
			want:       errInvalidEvidenceWorkingDirectory,
		},
		{
			name:       "missing_expected_path",
			working:    directory,
			configured: filename,
			want:       errInvalidEvidenceDestination,
		},
		{
			name:       "relative_expected_path",
			working:    directory,
			expected:   filename,
			configured: filename,
			want:       errInvalidEvidenceDestination,
		},
		{
			name:       "unnormalized_expected_path",
			working:    directory,
			expected:   directory + separator + "." + separator + filename,
			configured: filename,
			want:       errInvalidEvidenceDestination,
		},
		{
			name:     "missing_configured_path",
			working:  directory,
			expected: expected,
			want:     errInvalidManagedEvidencePath,
		},
		{
			name:       "different_filename",
			working:    directory,
			expected:   expected,
			configured: "different.jsonl",
			want:       errManagedEvidencePathMismatch,
		},
		{
			name:       "different_absolute_directory",
			working:    directory,
			expected:   expected,
			configured: filepath.Join(directory, "other", filename),
			want:       errManagedEvidencePathMismatch,
		},
		{
			name:       "different_case",
			working:    directory,
			expected:   expected,
			configured: "HOST-MANAGED.JSONL",
			want:       errManagedEvidencePathMismatch,
		},
		{
			name:       "relative_parent_traversal",
			working:    directory,
			expected:   expected,
			configured: "other" + separator + ".." + separator + filename,
			want:       errInvalidManagedEvidencePath,
		},
		{
			name:     "absolute_parent_traversal",
			working:  directory,
			expected: expected,
			configured: directory + separator + "other" +
				separator + ".." + separator + filename,
			want: errInvalidManagedEvidencePath,
		},
		{
			name:       "directory_instead_of_filename",
			working:    directory,
			expected:   expected,
			configured: ".",
			want:       errInvalidManagedEvidencePath,
		},
		{
			name:       "trailing_separator",
			working:    directory,
			expected:   expected,
			configured: filename + separator,
			want:       errInvalidManagedEvidencePath,
		},
		{
			name:       "null_character",
			working:    directory,
			expected:   expected,
			configured: "sensitive\x00filename",
			want:       errInvalidManagedEvidencePath,
		},
		{
			name:       "blank_configured_path",
			working:    directory,
			expected:   expected,
			configured: "   ",
			want:       errInvalidManagedEvidencePath,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateManagedEvidencePath(
				test.working,
				test.expected,
				test.configured,
			)

			assertEvidenceDestinationError(t, err, test.want)
		})
	}
}

func TestValidateManagedEvidencePathWindowsAmbiguity(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-specific path semantics")
	}

	directory := t.TempDir()
	expected := filepath.Join(directory, "host-managed.jsonl")

	tests := []struct {
		name       string
		configured string
	}{
		{
			name:       "drive_relative_path",
			configured: `C:host-managed.jsonl`,
		},
		{
			name:       "volume_relative_rooted_path",
			configured: `\host-managed.jsonl`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateManagedEvidencePath(
				directory,
				expected,
				test.configured,
			)

			assertEvidenceDestinationError(
				t,
				err,
				errInvalidManagedEvidencePath,
			)
		})
	}
}
