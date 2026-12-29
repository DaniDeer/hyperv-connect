//go:build linux

package guest

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestGuestServiceExecutableNativeRootMetadata(t *testing.T) {
	info, err := os.Lstat("/")
	if err != nil {
		t.Fatal(err)
	}

	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat == nil {
		t.Fatal("missing native root metadata")
	}

	actual, available, err := observeNativeGuestServicePath(
		t.Context(),
		"/",
	)

	expected := guestServicePathMetadata{
		mode: info.Mode(),
		uid:  stat.Uid,
	}

	if err != nil || !available || actual != expected {
		t.Fatalf(
			"native root metadata: actual=%+v want=%+v available=%v error=%v",
			actual,
			expected,
			available,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeExplicitAbsence(t *testing.T) {
	for _, cause := range []error{
		fs.ErrNotExist,
		syscall.ENOENT,
		&fs.PathError{
			Op:   "lstat",
			Path: "/fixture",
			Err:  syscall.ENOENT,
		},
	} {
		actual, available, err := observeNativeGuestServicePathWith(
			t.Context(),
			"/fixture",
			func(string) (fs.FileInfo, error) {
				return nil, cause
			},
		)

		if available ||
			actual != (guestServicePathMetadata{}) ||
			err != nil {
			t.Fatalf(
				"explicit absence: available=%v metadata=%+v error=%v",
				available,
				actual,
				err,
			)
		}
	}
}

func TestGuestServiceExecutableNativeInconsistentAbsence(t *testing.T) {
	actual, available, err := observeNativeGuestServicePathWith(
		t.Context(),
		"/fixture",
		func(string) (fs.FileInfo, error) {
			return guestServiceNativeMetadataFixture(),
				fs.ErrNotExist
		},
	)

	if available ||
		actual != (guestServicePathMetadata{}) ||
		!errors.Is(err, fs.ErrNotExist) {
		t.Fatalf(
			"inconsistent absence: available=%v metadata=%+v error=%v",
			available,
			actual,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeLstatSuccessfulCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	actual, available, err := observeNativeGuestServicePathWith(
		ctx,
		"/fixture",
		func(string) (fs.FileInfo, error) {
			cancel()

			return guestServiceNativeMetadataFixture(), nil
		},
	)

	if available ||
		actual != (guestServicePathMetadata{}) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf(
			"cancelled successful observation: available=%v metadata=%+v error=%v",
			available,
			actual,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeReadlinkSuccessfulCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	actual, err := readNativeGuestServiceLinkWith(
		ctx,
		"/fixture",
		func(string) (string, error) {
			cancel()

			return "target", nil
		},
	)

	if actual != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf(
			"cancelled successful readlink: actual=%q error=%v",
			actual,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeMissingContext(t *testing.T) {
	actual, available, err := observeNativeGuestServicePath(
		nil, //nolint:staticcheck // Explicit invalid-context regression.
		"/",
	)

	if available ||
		actual != (guestServicePathMetadata{}) ||
		!errors.Is(err, errGuestServiceExecutablesUnavailable) {
		t.Fatalf(
			"missing metadata context: available=%v error=%v",
			available,
			err,
		)
	}

	target, err := readNativeGuestServiceLink(
		nil, //nolint:staticcheck // Explicit invalid-context regression.
		"/fixture",
	)

	if target != "" ||
		!errors.Is(err, errGuestServiceExecutablesUnavailable) {
		t.Fatalf(
			"missing readlink context: target=%q error=%v",
			target,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeResolutionMissingContext(t *testing.T) {
	actual, err := resolveGuestServiceExecutables(
		nil, //nolint:staticcheck // Explicit invalid-context regression.
	)

	assertGuestServiceExecutableFailure(
		t,
		actual,
		err,
		nil,
	)
}

func TestGuestServiceExecutableNativeUnsupportedExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	actual, err := resolveUnsupportedGuestServiceExecutables(ctx)

	assertGuestServiceExecutableFailure(
		t,
		actual,
		err,
		errUnsupportedGuestPlatform,
	)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unsupported platform lost deadline evidence: %v", err)
	}
}
