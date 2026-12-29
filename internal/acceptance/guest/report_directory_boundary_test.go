package guest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGuestReportDirectoryExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	destination := filepath.Join(t.TempDir(), "evidence")

	err := validateGuestReportDirectoryWith(
		ctx,
		destination,
		func(string) (os.FileInfo, error) {
			t.Fatal("expired validation reached filesystem")
			return nil, nil
		},
	)

	if !errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired validation context: %v", err)
	}

	created, err := createGuestReportDirectory(ctx, destination)

	if created ||
		!errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired creation context: %v %v", created, err)
	}
}

func TestGuestReportDirectoryParentObservationFailure(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "evidence")
	failure := errors.New("parent observation failed")

	err := validateGuestReportDirectoryWith(
		t.Context(),
		destination,
		func(path string) (os.FileInfo, error) {
			if path != filepath.Dir(destination) {
				t.Fatalf("unexpected observation: %q", path)
			}

			return nil, failure
		},
	)

	if !errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, errGuestReportDirectoryParent) ||
		!errors.Is(err, failure) {
		t.Fatalf("parent observation failure: %v", err)
	}
}

func TestGuestReportDirectoryMissingParentObservation(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "evidence")

	err := validateGuestReportDirectoryWith(
		t.Context(),
		destination,
		func(path string) (os.FileInfo, error) {
			if path != filepath.Dir(destination) {
				t.Fatalf("unexpected observation: %q", path)
			}

			return nil, nil
		},
	)

	if !errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, errGuestReportDirectoryParent) {
		t.Fatalf("missing parent observation: %v", err)
	}
}

func TestGuestReportDirectoryInconsistentAbsence(t *testing.T) {
	parent := t.TempDir()
	destination := filepath.Join(parent, "evidence")

	parentInfo, err := os.Lstat(parent)
	if err != nil {
		t.Fatal(err)
	}

	created, err := createGuestReportDirectoryWith(
		t.Context(),
		destination,
		func(path string) (os.FileInfo, error) {
			if path == destination {
				return parentInfo, os.ErrNotExist
			}

			return parentInfo, nil
		},
		func(string, os.FileMode) error {
			t.Fatal("inconsistent absence permitted creation")
			return nil
		},
	)

	if created ||
		!errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, os.ErrNotExist) {
		t.Fatalf("inconsistent absence: %v %v", created, err)
	}
}

func TestGuestReportDirectoryCombinedParentCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	destination := filepath.Join(t.TempDir(), "evidence")
	failure := errors.New("parent observation interrupted")

	err := validateGuestReportDirectoryWith(
		ctx,
		destination,
		func(string) (os.FileInfo, error) {
			cancel()
			return nil, failure
		},
	)

	if !errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, failure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("combined parent cancellation: %v", err)
	}
}

func TestGuestReportDirectoryCombinedDestinationCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	destination := filepath.Join(t.TempDir(), "evidence")
	failure := errors.New("destination observation interrupted")

	created, err := createGuestReportDirectoryWith(
		ctx,
		destination,
		func(path string) (os.FileInfo, error) {
			if path == destination {
				cancel()
				return nil, failure
			}

			return os.Lstat(path)
		},
		func(string, os.FileMode) error {
			t.Fatal("cancelled observation permitted creation")
			return nil
		},
	)

	if created ||
		!errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, failure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("combined destination cancellation: %v %v", created, err)
	}
}

func TestGuestReportDirectoryCombinedCreationCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	destination := filepath.Join(t.TempDir(), "evidence")
	failure := errors.New("creation interrupted")

	created, err := createGuestReportDirectoryWith(
		ctx,
		destination,
		os.Lstat,
		func(string, os.FileMode) error {
			cancel()
			return failure
		},
	)

	if created ||
		!errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, failure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("combined creation cancellation: %v %v", created, err)
	}
}

func TestGuestReportDirectoryNativeCollisionError(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "evidence")

	created, err := createGuestReportDirectoryWith(
		t.Context(),
		destination,
		os.Lstat,
		func(path string, mode os.FileMode) error {
			if path != destination || mode != 0o700 {
				t.Fatalf("unexpected creation request: %q %v", path, mode)
			}

			// A different owner acquires the destination after
			// successful preflight observation.
			if err := os.Mkdir(destination, 0o700); err != nil {
				t.Fatal(err)
			}

			// The attempted acquisition must now fail.
			return os.Mkdir(destination, 0o700)
		},
	)

	if created ||
		!errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, errGuestReportDirectoryExists) ||
		!errors.Is(err, os.ErrExist) {
		t.Fatalf("native creation collision: %v %v", created, err)
	}

	info, err := os.Lstat(destination)
	if err != nil || !info.IsDir() {
		t.Fatalf("competing resource lost: %v", err)
	}
}

func TestGuestReportDirectoryNativeCancelledValidation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	destination := filepath.Join(t.TempDir(), "evidence")

	err := validateGuestReportDirectory(ctx, destination)

	if !errors.Is(err, errGuestReportDirectory) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("native validation cancellation: %v", err)
	}
}
