package artifact

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOpenRegularArtifactFileValid(t *testing.T) {
	directory := t.TempDir()

	const filename = "artifact.exe"
	const content = "qualified artifact contents"

	writeArtifactFileFixture(t, directory, filename, content)

	root := artifactFileRootFixture(t, directory)

	file, err := openRegularArtifactFile(root, filename)
	if err != nil {
		t.Fatalf("openRegularArtifactFile() failed: %v", err)
	}

	if file == nil {
		t.Fatal("openRegularArtifactFile() returned a nil file")
	}

	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Errorf("artifact file close failed: %v", err)
		}
	})

	actual, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}

	if string(actual) != content {
		t.Error("opened artifact contents do not match the fixture")
	}

	if _, err := file.Write([]byte("unexpected write")); err == nil {
		t.Error("artifact file was not opened read-only")
	}

	if _, err := root.Stat("."); err != nil {
		t.Errorf("artifact root was not preserved: %v", err)
	}
}

func TestAcquireRegularArtifactFileValid(t *testing.T) {
	directory := t.TempDir()

	const filename = "artifact.exe"

	writeArtifactFileFixture(t, directory, filename, "artifact contents")

	root := artifactFileRootFixture(t, directory)

	var opened *os.File
	calls := 0

	file, err := acquireRegularArtifactFile(
		root,
		filename,
		func(actualRoot *os.Root, actualName string) (*os.File, error) {
			calls++

			if actualRoot != root || actualName != filename {
				t.Error("unexpected artifact acquisition arguments")
			}

			var err error

			opened, err = actualRoot.Open(actualName)

			return opened, err
		},
	)

	if err != nil {
		t.Fatalf("acquireRegularArtifactFile() failed: %v", err)
	}

	if file == nil {
		t.Fatal("acquireRegularArtifactFile() returned a nil file")
	}

	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Errorf("artifact file close failed: %v", err)
		}
	})

	if calls != 1 {
		t.Errorf("artifact open calls = %d, want 1", calls)
	}

	if file != opened {
		t.Error("acquired file ownership was not transferred")
	}
}

func TestAcquireRegularArtifactFileInvalidPreconditions(t *testing.T) {
	directory := t.TempDir()

	root := artifactFileRootFixture(t, directory)

	writeArtifactFileFixture(t, directory, "artifact.exe", "artifact")

	if err := os.Mkdir(
		filepath.Join(directory, "nested"),
		0o700,
	); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		root     *os.Root
		filename string
		want     error
	}{
		{
			"invalid_filename",
			root,
			"../artifact.exe",
			errInvalidArtifactFilename,
		},
		{
			"missing_root",
			nil,
			"artifact.exe",
			errArtifactFileUnavailable,
		},
		{
			"missing_artifact",
			root,
			"missing.exe",
			errArtifactFileUnavailable,
		},
		{
			"directory_artifact",
			root,
			"nested",
			errInvalidArtifactFileType,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			calls := 0

			got, err := acquireRegularArtifactFile(
				test.root,
				test.filename,
				func(*os.Root, string) (*os.File, error) {
					calls++

					return nil, errors.New("unexpected open operation")
				},
			)

			assertArtifactAcquisitionFailure(
				t, got, err, test.want,
			)

			if calls != 0 {
				t.Error("invalid artifact reached the open operation")
			}
		})
	}
}

func TestAcquireRegularArtifactFileOpenFailure(t *testing.T) {
	directory := t.TempDir()

	const filename = "artifact.exe"

	writeArtifactFileFixture(t, directory, filename, "artifact")

	root := artifactFileRootFixture(t, directory)

	t.Run("missing_open_operation", func(t *testing.T) {
		got, err := acquireRegularArtifactFile(
			root, filename, nil,
		)

		assertArtifactAcquisitionFailure(
			t, got, err, errArtifactFileUnavailable,
		)
	})

	t.Run("underlying_open_failure", func(t *testing.T) {
		calls := 0

		got, err := acquireRegularArtifactFile(
			root,
			filename,
			func(*os.Root, string) (*os.File, error) {
				calls++

				return nil, errors.New("sensitive underlying diagnostics")
			},
		)

		assertArtifactAcquisitionFailure(
			t, got, err, errArtifactFileUnavailable,
		)

		if calls != 1 {
			t.Errorf("artifact open calls = %d, want 1", calls)
		}
	})

	t.Run("nil_successful_handle", func(t *testing.T) {
		got, err := acquireRegularArtifactFile(
			root,
			filename,
			func(*os.Root, string) (*os.File, error) {
				return nil, nil
			},
		)

		assertArtifactAcquisitionFailure(
			t, got, err, errArtifactFileUnavailable,
		)
	})

	t.Run("partial_handle_after_open_failure", func(t *testing.T) {
		var opened *os.File

		got, err := acquireRegularArtifactFile(
			root,
			filename,
			func(actualRoot *os.Root, name string) (*os.File, error) {
				var err error

				opened, err = actualRoot.Open(name)
				if err != nil {
					t.Fatal(err)
				}

				return opened, errors.New("incomplete acquisition")
			},
		)

		assertArtifactAcquisitionFailure(
			t, got, err, errArtifactFileUnavailable,
		)

		assertAcquisitionHandleClosed(t, opened)
	})
}

func TestAcquireRegularArtifactFileChanged(t *testing.T) {
	tests := []struct {
		name     string
		mutation string
	}{
		{"different_opened_file", "different"},
		{"replacement_before_open", "replace"},
		{"modified_file_before_open", "modify"},
		{"symbolic_link_substitution", "symlink"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()

			const filename = "artifact.exe"
			const replacementName = "replacement.exe"

			originalPath := writeArtifactFileFixture(
				t, directory, filename, "original",
			)

			replacementPath := writeArtifactFileFixture(
				t, directory, replacementName, "replacement",
			)

			root := artifactFileRootFixture(t, directory)

			var opened *os.File

			got, err := acquireRegularArtifactFile(
				root,
				filename,
				func(actualRoot *os.Root, name string) (*os.File, error) {
					switch test.mutation {
					case "different":
						name = replacementName

					case "replace":
						if err := os.Rename(
							originalPath,
							filepath.Join(directory, "original.exe"),
						); err != nil {
							t.Fatal(err)
						}

						if err := os.Rename(
							replacementPath, originalPath,
						); err != nil {
							t.Fatal(err)
						}

					case "modify":
						writeArtifactFileFixture(
							t, directory, filename,
							"modified artifact contents",
						)

					case "symlink":
						if err := os.Rename(
							originalPath,
							filepath.Join(directory, "original.exe"),
						); err != nil {
							t.Fatal(err)
						}

						if err := os.Symlink(
							"original.exe", originalPath,
						); err != nil {
							if runtime.GOOS == "windows" {
								t.Skipf("symbolic links unavailable: %v", err)
							}

							t.Fatal(err)
						}
					}

					var err error

					opened, err = actualRoot.Open(name)
					if err != nil {
						t.Fatal(err)
					}

					return opened, nil
				},
			)

			assertArtifactAcquisitionFailure(
				t, got, err, errArtifactFileChanged,
			)

			assertAcquisitionHandleClosed(t, opened)
		})
	}
}

func assertArtifactAcquisitionFailure(
	t *testing.T,
	got *os.File,
	err error,
	want error,
) {
	t.Helper()

	if got != nil {
		if closeErr := got.Close(); closeErr != nil {
			t.Errorf("unexpected artifact file close failed: %v", closeErr)
		}

		t.Error("artifact acquisition returned a partial file handle")
	}

	if !errors.Is(err, want) {
		t.Fatalf("artifact acquisition error = %v, want %v", err, want)
	}

	if err.Error() != want.Error() {
		t.Error("artifact acquisition returned noncanonical diagnostics")
	}
}

func assertAcquisitionHandleClosed(t *testing.T, file *os.File) {
	t.Helper()

	if file == nil {
		t.Fatal("expected an acquired file handle")
	}

	if _, err := file.Stat(); err == nil {
		if closeErr := file.Close(); closeErr != nil {
			t.Errorf("artifact file cleanup failed: %v", closeErr)
		}

		t.Error("unsuccessful acquisition did not close the file handle")
	}
}
