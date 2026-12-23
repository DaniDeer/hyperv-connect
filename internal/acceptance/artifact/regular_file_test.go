package artifact

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func artifactFileRootFixture(
	t *testing.T,
	directory string,
) *os.Root {
	t.Helper()

	root, err := openArtifactDirectory(directory)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Errorf("artifact root close failed: %v", err)
		}
	})

	return root
}

func writeArtifactFileFixture(
	t *testing.T,
	directory string,
	filename string,
	content string,
) string {
	t.Helper()

	path := filepath.Join(directory, filename)

	// #nosec G703 -- Writes a controlled fixture inside a test-owned directory.
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestInspectRegularArtifactFileValid(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		content  string
	}{
		{
			"nonempty_artifact",
			"artifact.exe",
			"artifact contents",
		},
		{
			"empty_artifact",
			"empty.exe",
			"",
		},
		{
			"checksum_manifest",
			"SHA256SUMS",
			"manifest contents",
		},
		{
			"build_metadata",
			"build-info.txt",
			"build metadata",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()

			path := writeArtifactFileFixture(
				t, directory, test.filename, test.content,
			)

			root := artifactFileRootFixture(t, directory)

			got, err := inspectRegularArtifactFile(
				root, test.filename,
			)
			if err != nil {
				t.Fatalf("inspectRegularArtifactFile() failed: %v", err)
			}

			if got == nil {
				t.Fatal("inspectRegularArtifactFile() returned nil file information")
			}

			expected, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}

			if !got.Mode().IsRegular() {
				t.Error("observed artifact is not a regular file")
			}

			if !os.SameFile(got, expected) {
				t.Error("artifact file identity does not match the fixture")
			}

			if got.Size() != int64(len(test.content)) {
				t.Error("incorrect artifact file size")
			}
		})
	}
}

func TestInspectRegularArtifactFileInvalidFilename(t *testing.T) {
	root := artifactFileRootFixture(t, t.TempDir())

	tests := []struct {
		name     string
		filename string
	}{
		{"empty_filename", ""},
		{"current_directory", "."},
		{"parent_directory", ".."},
		{"parent_traversal", "../artifact.exe"},
		{"absolute_path", "/artifact.exe"},
		{"subdirectory", "nested/artifact.exe"},
		{"windows_path", `C:\artifact.exe`},
		{"reserved_filename", "CON.txt"},
		{"trailing_dot", "artifact.exe."},
		{"null_character", "artifact\x00.exe"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := inspectRegularArtifactFile(
				root, test.filename,
			)

			assertArtifactFileInspectionFailure(
				t, got, err, errInvalidArtifactFilename,
			)
		})
	}
}

func TestInspectRegularArtifactFileUnavailable(t *testing.T) {
	root := artifactFileRootFixture(t, t.TempDir())

	tests := []struct {
		name string
		root *os.Root
	}{
		{"missing_root", nil},
		{"missing_artifact", root},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := inspectRegularArtifactFile(
				test.root, "missing.exe",
			)

			assertArtifactFileInspectionFailure(
				t, got, err, errArtifactFileUnavailable,
			)
		})
	}
}

func TestInspectRegularArtifactFileClosedRoot(t *testing.T) {
	directory := t.TempDir()

	root, err := openArtifactDirectory(directory)
	if err != nil {
		t.Fatal(err)
	}

	if err := root.Close(); err != nil {
		t.Fatal(err)
	}

	got, err := inspectRegularArtifactFile(
		root, "artifact.exe",
	)

	assertArtifactFileInspectionFailure(
		t, got, err, errArtifactFileUnavailable,
	)
}

func TestInspectRegularArtifactFileDirectory(t *testing.T) {
	directory := t.TempDir()

	if err := os.Mkdir(
		filepath.Join(directory, "artifact.exe"),
		0o700,
	); err != nil {
		t.Fatal(err)
	}

	root := artifactFileRootFixture(t, directory)

	got, err := inspectRegularArtifactFile(
		root, "artifact.exe",
	)

	assertArtifactFileInspectionFailure(
		t, got, err, errInvalidArtifactFileType,
	)
}

func TestInspectRegularArtifactFileSymbolicLink(t *testing.T) {
	directory := t.TempDir()

	internal := writeArtifactFileFixture(
		t, directory, "internal.exe", "internal",
	)

	external := writeArtifactFileFixture(
		t, t.TempDir(), "external.exe", "external",
	)

	existingDirectory := t.TempDir()

	tests := []struct {
		name   string
		target string
	}{
		{"internal_target", filepath.Base(internal)},
		{"external_target", external},
		{"missing_target", "missing.exe"},
		{"directory_target", existingDirectory},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			filename := test.name + ".exe"

			if err := os.Symlink(
				test.target,
				filepath.Join(directory, filename),
			); err != nil {
				if runtime.GOOS == "windows" {
					t.Skipf("symbolic links unavailable: %v", err)
				}

				t.Fatal(err)
			}

			root := artifactFileRootFixture(t, directory)

			got, err := inspectRegularArtifactFile(root, filename)

			assertArtifactFileInspectionFailure(
				t, got, err, errInvalidArtifactFileType,
			)
		})
	}
}

func assertArtifactFileInspectionFailure(
	t *testing.T,
	got os.FileInfo,
	err error,
	want error,
) {
	t.Helper()

	if !errors.Is(err, want) {
		t.Fatalf("inspectRegularArtifactFile() error = %v, want %v", err, want)
	}

	if err.Error() != want.Error() {
		t.Error("inspectRegularArtifactFile() returned noncanonical diagnostics")
	}

	if got != nil {
		t.Error("inspectRegularArtifactFile() returned partial file information")
	}
}
