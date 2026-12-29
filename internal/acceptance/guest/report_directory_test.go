package guest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestGuestReportDirectoryValidateAvailable(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "guest evidence")

	if err := validateGuestReportDirectory(
		t.Context(),
		destination,
	); err != nil {
		t.Fatalf("available destination rejected: %v", err)
	}

	if _, err := os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("validation modified destination: %v", err)
	}
}

func TestGuestReportDirectoryCreatePrivate(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "guest evidence")

	created, err := createGuestReportDirectory(t.Context(), destination)
	if err != nil || !created {
		t.Fatalf("directory creation: created=%v err=%v", created, err)
	}

	info, err := os.Lstat(destination)
	if err != nil {
		t.Fatal(err)
	}

	if !info.IsDir() {
		t.Fatal("created resource is not a directory")
	}

	if runtime.GOOS == "linux" && info.Mode().Perm() != 0o700 {
		t.Fatalf("unexpected directory permissions: %v", info.Mode())
	}

	created, err = createGuestReportDirectory(t.Context(), destination)
	if created ||
		!errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, errGuestReportDirectoryExists) {
		t.Fatalf("repeated acquisition: created=%v err=%v", created, err)
	}
}

func TestGuestReportDirectoryExistingDestinations(t *testing.T) {
	parent := t.TempDir()
	existingDirectory := t.TempDir()

	file, err := os.CreateTemp(parent, "existing-*")
	if err != nil {
		t.Fatal(err)
	}

	existingFile := file.Name()

	_, writeErr := file.WriteString("preserved evidence")
	closeErr := file.Close()

	if err := errors.Join(writeErr, closeErr); err != nil {
		t.Fatal(err)
	}

	for _, destination := range []string{
		existingDirectory,
		existingFile,
	} {
		t.Run(filepath.Base(destination), func(t *testing.T) {
			err := validateGuestReportDirectory(t.Context(), destination)

			if !errors.Is(err, errGuestReportDirectory) ||
				!errors.Is(err, errGuestReportDirectoryExists) {
				t.Fatalf("existing destination validation: %v", err)
			}

			created, err := createGuestReportDirectory(
				t.Context(),
				destination,
			)

			if created ||
				!errors.Is(err, errGuestReportDirectoryExists) {
				t.Fatalf("existing destination acquired: %v %v", created, err)
			}

			if _, err := os.Lstat(destination); err != nil {
				t.Fatalf("existing resource lost: %v", err)
			}
		})
	}

	info, err := os.Stat(existingFile)
	if err != nil {
		t.Fatal(err)
	}

	if info.Size() != int64(len("preserved evidence")) {
		t.Fatalf("existing file modified: size=%d", info.Size())
	}
}

func TestGuestReportDirectoryExistingSymlinks(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native Linux symbolic link regression")
	}

	parent := t.TempDir()

	for _, target := range []string{
		t.TempDir(),
		filepath.Join(parent, "missing"),
	} {
		destination := filepath.Join(
			parent,
			filepath.Base(target)+"-link",
		)

		if err := os.Symlink(target, destination); err != nil {
			t.Fatal(err)
		}

		err := validateGuestReportDirectory(t.Context(), destination)
		if !errors.Is(err, errGuestReportDirectoryExists) {
			t.Fatalf("symbolic link not rejected: %v", err)
		}

		created, err := createGuestReportDirectory(
			t.Context(),
			destination,
		)

		if created ||
			!errors.Is(err, errGuestReportDirectoryExists) {
			t.Fatalf("symbolic link acquired: %v %v", created, err)
		}

		actual, err := os.Readlink(destination)
		if err != nil || actual != target {
			t.Fatalf("symbolic link modified: %q %v", actual, err)
		}
	}
}

func TestGuestReportDirectoryMissingParent(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "missing")
	destination := filepath.Join(parent, "evidence")

	err := validateGuestReportDirectory(t.Context(), destination)

	if !errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, errGuestReportDirectoryParent) {
		t.Fatalf("missing parent validation: %v", err)
	}

	created, err := createGuestReportDirectory(t.Context(), destination)

	if created || !errors.Is(err, errGuestReportDirectoryParent) {
		t.Fatalf("missing parent acquisition: %v %v", created, err)
	}

	if _, err := os.Lstat(parent); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing parent was created: %v", err)
	}
}

func TestGuestReportDirectoryNonDirectoryParent(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "parent-*")
	if err != nil {
		t.Fatal(err)
	}

	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	destination := filepath.Join(file.Name(), "evidence")

	err = validateGuestReportDirectory(t.Context(), destination)

	if !errors.Is(err, errGuestReportDirectoryParent) {
		t.Fatalf("non-directory parent not rejected: %v", err)
	}
}

func TestGuestReportDirectorySymlinkParent(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native Linux symbolic link regression")
	}

	parent := filepath.Join(t.TempDir(), "linked-parent")

	if err := os.Symlink(t.TempDir(), parent); err != nil {
		t.Fatal(err)
	}

	destination := filepath.Join(parent, "evidence")

	err := validateGuestReportDirectory(t.Context(), destination)

	if !errors.Is(err, errGuestReportDirectoryParent) {
		t.Fatalf("symbolic link parent not rejected: %v", err)
	}
}

func TestGuestReportDirectoryInvalidPaths(t *testing.T) {
	parent := t.TempDir()
	separator := string(os.PathSeparator)

	for _, destination := range []string{
		"",
		"evidence",
		filepath.VolumeName(parent) + separator,
		parent + separator + "." + separator + "evidence",
		parent + separator + ".." + separator + "evidence",
		parent + separator + "evidence" + separator,
		filepath.Join(parent, "invalid\x00path"),
		filepath.Join(parent, "invalid\npath"),
		filepath.Join(parent, "   "),
	} {
		t.Run(destination, func(t *testing.T) {
			err := validateGuestReportDirectoryWith(
				t.Context(),
				destination,
				func(string) (os.FileInfo, error) {
					t.Fatal("invalid destination reached filesystem")
					return nil, nil
				},
			)

			if !errors.Is(err, errGuestReportDirectory) ||
				!errors.Is(err, errGuestReportDirectoryPath) {
				t.Fatalf("invalid path classification: %v", err)
			}
		})
	}
}

func TestGuestReportDirectoryCreationRace(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "evidence")
	calls := 0

	created, err := createGuestReportDirectoryWith(
		t.Context(),
		destination,
		os.Lstat,
		func(path string, mode os.FileMode) error {
			calls++

			if path != destination || mode != 0o700 {
				t.Fatalf("unexpected creation request: %q %v", path, mode)
			}

			return os.ErrExist
		},
	)

	if created || calls != 1 ||
		!errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, errGuestReportDirectoryExists) ||
		!errors.Is(err, os.ErrExist) {
		t.Fatalf("creation race: created=%v calls=%d err=%v",
			created, calls, err)
	}
}

func TestGuestReportDirectoryCreationFailure(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "evidence")
	failure := errors.New("filesystem creation failed")

	created, err := createGuestReportDirectoryWith(
		t.Context(),
		destination,
		os.Lstat,
		func(string, os.FileMode) error {
			return failure
		},
	)

	if created ||
		!errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, failure) {
		t.Fatalf("creation failure: created=%v err=%v", created, err)
	}
}

func TestGuestReportDirectoryInspectionFailure(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "evidence")
	failure := errors.New("filesystem inspection failed")

	err := validateGuestReportDirectoryWith(
		t.Context(),
		destination,
		func(path string) (os.FileInfo, error) {
			if path == destination {
				return nil, failure
			}

			return os.Lstat(path)
		},
	)

	if !errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, failure) {
		t.Fatalf("inspection failure classification: %v", err)
	}
}

func TestGuestReportDirectoryMixedAbsence(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "evidence")
	failure := errors.New("additional inspection failure")

	created, err := createGuestReportDirectoryWith(
		t.Context(),
		destination,
		func(path string) (os.FileInfo, error) {
			if path == destination {
				return nil, errors.Join(os.ErrNotExist, failure)
			}

			return os.Lstat(path)
		},
		func(string, os.FileMode) error {
			t.Fatal("ambiguous absence accepted")
			return nil
		},
	)

	if created ||
		!errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, failure) {
		t.Fatalf("mixed absence classification: %v %v", created, err)
	}
}

func TestGuestReportDirectoryInconsistentInspection(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "evidence")

	created, err := createGuestReportDirectoryWith(
		t.Context(),
		destination,
		func(path string) (os.FileInfo, error) {
			if path == destination {
				return nil, nil
			}

			return os.Lstat(path)
		},
		func(string, os.FileMode) error {
			t.Fatal("inconsistent observation accepted")
			return nil
		},
	)

	if created || !errors.Is(err, errGuestReportDirectory) {
		t.Fatalf("inconsistent observation: %v %v", created, err)
	}
}

func TestGuestReportDirectoryCancelledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	destination := filepath.Join(t.TempDir(), "evidence")

	created, err := createGuestReportDirectoryWith(
		ctx,
		destination,
		func(string) (os.FileInfo, error) {
			t.Fatal("cancelled operation reached inspection")
			return nil, nil
		},
		func(string, os.FileMode) error {
			t.Fatal("cancelled operation reached creation")
			return nil
		},
	)

	if created ||
		!errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled acquisition: %v %v", created, err)
	}
}

func TestGuestReportDirectoryCancelledDuringInspection(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	destination := filepath.Join(t.TempDir(), "evidence")
	calls := 0

	created, err := createGuestReportDirectoryWith(
		ctx,
		destination,
		func(path string) (os.FileInfo, error) {
			calls++

			info, err := os.Lstat(path)
			cancel()

			return info, err
		},
		func(string, os.FileMode) error {
			t.Fatal("creation continued after cancellation")
			return nil
		},
	)

	if created || calls != 1 ||
		!errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("inspection cancellation: %v %d %v",
			created, calls, err)
	}
}

func TestGuestReportDirectoryCancelledAfterCreation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	destination := filepath.Join(t.TempDir(), "evidence")

	created, err := createGuestReportDirectoryWith(
		ctx,
		destination,
		os.Lstat,
		func(path string, mode os.FileMode) error {
			if path != destination || mode != 0o700 {
				t.Fatalf("unexpected creation request: %q %v", path, mode)
			}

			if err := os.Mkdir(destination, 0o700); err != nil {
				return err
			}

			cancel()

			return nil
		},
	)

	if !created ||
		!errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("acquired ownership lost: created=%v err=%v", created, err)
	}

	info, err := os.Lstat(destination)
	if err != nil || !info.IsDir() {
		t.Fatalf("acquired directory lost: %v", err)
	}
}

func TestGuestReportDirectoryInvalidDependencies(t *testing.T) {
	var missing context.Context

	destination := filepath.Join(t.TempDir(), "evidence")

	inspect := func(string) (os.FileInfo, error) {
		t.Fatal("invalid dependencies reached inspection")
		return nil, nil
	}

	create := func(string, os.FileMode) error {
		t.Fatal("invalid dependencies reached creation")
		return nil
	}

	for _, err := range []error{
		validateGuestReportDirectoryWith(missing, destination, inspect),
		validateGuestReportDirectoryWith(t.Context(), destination, nil),
	} {
		if !errors.Is(err, errGuestReportDirectory) {
			t.Fatalf("invalid validation dependencies: %v", err)
		}
	}

	for _, test := range []struct {
		ctx     context.Context
		inspect guestReportDirectoryInspect
		create  guestReportDirectoryCreate
	}{
		{missing, inspect, create},
		{t.Context(), nil, create},
		{t.Context(), inspect, nil},
	} {
		created, err := createGuestReportDirectoryWith(
			test.ctx,
			destination,
			test.inspect,
			test.create,
		)

		if created || !errors.Is(err, errGuestReportDirectory) {
			t.Fatalf("invalid creation dependencies: %v %v", created, err)
		}
	}
}
