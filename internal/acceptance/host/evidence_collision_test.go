package host

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestValidateDistinctEvidenceDestinationsValid(t *testing.T) {
	first := t.TempDir()
	second := t.TempDir()

	tests := []struct {
		name    string
		console string
		file    string
	}{
		{
			name:    "different_filenames_same_directory",
			console: filepath.Join(first, "host.log"),
			file:    filepath.Join(first, "managed.jsonl"),
		},
		{
			name:    "same_filename_different_directories",
			console: filepath.Join(first, "host.log"),
			file:    filepath.Join(second, "host.log"),
		},
		{
			name:    "case_variant_different_directories",
			console: filepath.Join(first, "host.log"),
			file:    filepath.Join(second, "HOST.LOG"),
		},
		{
			name:    "different_filenames_with_spaces",
			console: filepath.Join(first, "host evidence.log"),
			file:    filepath.Join(first, "managed evidence.jsonl"),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateDistinctEvidenceDestinations(
				test.console,
				test.file,
			)

			if err != nil {
				t.Fatalf("validateDistinctEvidenceDestinations() failed: %v", err)
			}
		})
	}

	for _, directory := range []string{first, second} {
		entries, err := os.ReadDir(directory)
		if err != nil {
			t.Fatalf("ReadDir() failed: %v", err)
		}

		if len(entries) != 0 {
			t.Fatal("collision validation created filesystem entries")
		}
	}
}

func TestValidateDistinctEvidenceDestinationsCollision(t *testing.T) {
	directory := t.TempDir()

	tests := []struct {
		name    string
		console string
		file    string
	}{
		{
			name:    "identical_destinations",
			console: "host.log",
			file:    "host.log",
		},
		{
			name:    "case_variant_destinations",
			console: "host.log",
			file:    "HOST.LOG",
		},
		{
			name:    "mixed_case_destinations",
			console: "Managed.JSONL",
			file:    "managed.jsonl",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateDistinctEvidenceDestinations(
				filepath.Join(directory, test.console),
				filepath.Join(directory, test.file),
			)

			assertEvidenceDestinationError(
				t,
				err,
				errEvidenceDestinationCollision,
			)
		})
	}
}

func TestValidateDistinctEvidenceDestinationsInvalid(t *testing.T) {
	directory := t.TempDir()
	console := filepath.Join(directory, "host.log")
	file := filepath.Join(directory, "managed.jsonl")

	tests := []struct {
		name    string
		console string
		file    string
		want    error
	}{
		{
			name: "empty_console_path",
			file: file,
			want: errInvalidEvidenceDestination,
		},
		{
			name:    "empty_file_path",
			console: console,
			want:    errInvalidEvidenceDestination,
		},
		{
			name:    "relative_console_path",
			console: "host.log",
			file:    file,
			want:    errInvalidEvidenceDestination,
		},
		{
			name:    "relative_file_path",
			console: console,
			file:    "managed.jsonl",
			want:    errInvalidEvidenceDestination,
		},
		{
			name: "unnormalized_console_path",
			console: directory + string(os.PathSeparator) +
				"." + string(os.PathSeparator) + "host.log",
			file: file,
			want: errInvalidEvidenceDestination,
		},
		{
			name:    "unnormalized_file_path",
			console: console,
			file: directory + string(os.PathSeparator) +
				"." + string(os.PathSeparator) + "managed.jsonl",
			want: errInvalidEvidenceDestination,
		},
		{
			name:    "missing_console_parent",
			console: filepath.Join(directory, "missing", "host.log"),
			file:    file,
			want:    errEvidenceParentUnavailable,
		},
		{
			name:    "missing_file_parent",
			console: console,
			file:    filepath.Join(directory, "missing", "managed.jsonl"),
			want:    errEvidenceParentUnavailable,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateDistinctEvidenceDestinations(
				test.console,
				test.file,
			)

			assertEvidenceDestinationError(t, err, test.want)
		})
	}
}

func TestValidateDistinctEvidenceDestinationsParentAlias(t *testing.T) {
	directory := t.TempDir()
	alias := filepath.Join(t.TempDir(), "directory-alias")

	if err := os.Symlink(directory, alias); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("directory symbolic link creation unavailable: %v", err)
		}

		t.Fatalf("Symlink() failed: %v", err)
	}

	tests := []struct {
		name    string
		console string
		file    string
		want    error
	}{
		{
			name:    "same_filename_aliased_directory",
			console: "host.log",
			file:    "host.log",
			want:    errEvidenceDestinationCollision,
		},
		{
			name:    "case_variant_filename_aliased_directory",
			console: "host.log",
			file:    "HOST.LOG",
			want:    errEvidenceDestinationCollision,
		},
		{
			name:    "different_filenames_aliased_directory",
			console: "host.log",
			file:    "managed.jsonl",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateDistinctEvidenceDestinations(
				filepath.Join(directory, test.console),
				filepath.Join(alias, test.file),
			)

			if test.want != nil {
				assertEvidenceDestinationError(t, err, test.want)
				return
			}

			if err != nil {
				t.Fatalf("validateDistinctEvidenceDestinations() failed: %v", err)
			}
		})
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatalf("ReadDir() failed: %v", err)
	}

	if len(entries) != 0 {
		t.Fatal("alias validation created filesystem entries")
	}
}
