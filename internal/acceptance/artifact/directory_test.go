package artifact

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOpenArtifactDirectoryValid(t *testing.T) {
	parent := t.TempDir()

	withSpaces := filepath.Join(parent, "artifact directory")

	if err := os.Mkdir(withSpaces, 0o700); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		path string
	}{
		{"existing_directory", parent},
		{"directory_with_spaces", withSpaces},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assertOpenedArtifactDirectory(
				t, test.path, test.path,
			)
		})
	}
}

func TestOpenArtifactDirectoryInvalid(t *testing.T) {
	directory := t.TempDir()

	tests := []struct {
		name string
		path string
	}{
		{"empty_path", ""},
		{"relative_directory", "artifacts"},
		{"current_directory", "."},
		{"relative_parent", ".."},
		{
			"unnormalized_absolute_path",
			directory + string(os.PathSeparator) + ".",
		},
		{
			"trailing_separator",
			directory + string(os.PathSeparator),
		},
		{
			"null_character",
			directory + "\x00",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root, err := openArtifactDirectory(test.path)

			assertArtifactDirectoryFailure(
				t, root, err, errInvalidArtifactDirectory,
			)
		})
	}
}

func TestOpenArtifactDirectoryUnavailable(t *testing.T) {
	parent := t.TempDir()

	file, err := os.CreateTemp(parent, "ordinary-file-")
	if err != nil {
		t.Fatal(err)
	}

	filename := file.Name()

	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		path string
	}{
		{
			"missing_directory",
			filepath.Join(parent, "missing"),
		},
		{
			"regular_file",
			filename,
		},
		{
			"file_as_parent_directory",
			filepath.Join(filename, "artifacts"),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root, err := openArtifactDirectory(test.path)

			assertArtifactDirectoryFailure(
				t, root, err, errArtifactDirectoryUnavailable,
			)
		})
	}
}

func TestOpenArtifactDirectoryAlias(t *testing.T) {
	target := t.TempDir()
	alias := filepath.Join(t.TempDir(), "artifact-alias")

	if err := os.Symlink(target, alias); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("directory symbolic links unavailable: %v", err)
		}

		t.Fatal(err)
	}

	assertOpenedArtifactDirectory(t, alias, target)
}

func TestOpenArtifactDirectoryContainment(t *testing.T) {
	parent := t.TempDir()

	directory := filepath.Join(parent, "artifacts")

	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}

	outside, err := os.CreateTemp(parent, "outside-")
	if err != nil {
		t.Fatal(err)
	}

	outsideName := filepath.Base(outside.Name())

	if err := outside.Close(); err != nil {
		t.Fatal(err)
	}

	root, err := openArtifactDirectory(directory)
	if err != nil {
		t.Fatalf("openArtifactDirectory() failed: %v", err)
	}

	if root == nil {
		t.Fatal("openArtifactDirectory() returned a nil root")
	}

	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Errorf("artifact root close failed: %v", err)
		}
	})

	file, err := root.Open(
		filepath.Join("..", outsideName),
	)

	if file != nil {
		if closeErr := file.Close(); closeErr != nil {
			t.Errorf("unexpected file close failed: %v", closeErr)
		}
	}

	if err == nil {
		t.Error("artifact root allowed access outside its directory")
	}
}

func assertOpenedArtifactDirectory(
	t *testing.T,
	path string,
	expectedPath string,
) {
	t.Helper()

	root, err := openArtifactDirectory(path)
	if err != nil {
		t.Fatalf("openArtifactDirectory() failed: %v", err)
	}

	if root == nil {
		t.Fatal("openArtifactDirectory() returned a nil root")
	}

	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Errorf("artifact root close failed: %v", err)
		}
	})

	actual, err := root.Stat(".")
	if err != nil {
		t.Fatal(err)
	}

	expected, err := os.Stat(expectedPath)
	if err != nil {
		t.Fatal(err)
	}

	if !actual.IsDir() {
		t.Error("acquired artifact root is not a directory")
	}

	if !os.SameFile(actual, expected) {
		t.Error("acquired artifact root has an unexpected directory identity")
	}
}

func assertArtifactDirectoryFailure(
	t *testing.T,
	root *os.Root,
	err error,
	want error,
) {
	t.Helper()

	if root != nil {
		if closeErr := root.Close(); closeErr != nil {
			t.Errorf("unexpected root close failed: %v", closeErr)
		}

		t.Error("openArtifactDirectory() returned a partial root")
	}

	if !errors.Is(err, want) {
		t.Fatalf("openArtifactDirectory() error = %v, want %v", err, want)
	}

	if err.Error() != want.Error() {
		t.Error("openArtifactDirectory() returned noncanonical diagnostics")
	}
}
