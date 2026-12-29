//go:build linux

package guest

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

type guestServiceNativeTestFileInfo struct {
	fs.FileInfo
	mode fs.FileMode
	sys  any
}

func (info guestServiceNativeTestFileInfo) Mode() fs.FileMode {
	return info.mode
}

func (info guestServiceNativeTestFileInfo) Sys() any {
	return info.sys
}

func guestServiceNativeMetadataFixture() fs.FileInfo {
	return guestServiceNativeTestFileInfo{
		mode: fs.ModeSetuid | 0o755,
		sys: &syscall.Stat_t{
			Uid: 42,
		},
	}
}

func TestGuestServiceExecutableNativeMetadata(t *testing.T) {
	actual, err := nativeGuestServicePathMetadata(
		guestServiceNativeMetadataFixture(),
	)

	expected := guestServicePathMetadata{
		mode: fs.ModeSetuid | 0o755,
		uid:  42,
	}

	if err != nil || actual != expected {
		t.Fatalf(
			"native metadata: actual=%+v want=%+v error=%v",
			actual,
			expected,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeInvalidMetadata(t *testing.T) {
	var missing *syscall.Stat_t

	for _, info := range []fs.FileInfo{
		nil,
		guestServiceNativeTestFileInfo{},
		guestServiceNativeTestFileInfo{sys: missing},
		guestServiceNativeTestFileInfo{sys: "invalid"},
	} {
		actual, err := nativeGuestServicePathMetadata(info)

		if actual != (guestServicePathMetadata{}) ||
			!errors.Is(err, errGuestServiceExecutablesUnavailable) {
			t.Fatalf(
				"invalid metadata: actual=%+v error=%v",
				actual,
				err,
			)
		}
	}
}

func TestGuestServiceExecutableNativeLstat(t *testing.T) {
	directory := t.TempDir()

	target := filepath.Join(directory, "fixture")
	link := filepath.Join(directory, "link")

	if err := os.WriteFile(
		target,
		[]byte("fixture"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink("fixture", link); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		value string
		kind  fs.FileMode
	}{
		{directory, fs.ModeDir},
		{target, 0},
		{link, fs.ModeSymlink},
	}

	for _, test := range tests {
		actual, available, err := observeNativeGuestServicePath(
			t.Context(),
			test.value,
		)

		if err != nil ||
			!available ||
			actual.mode.Type() != test.kind {
			t.Fatalf(
				"native observation: available=%v metadata=%+v error=%v",
				available,
				actual,
				err,
			)
		}
	}
}

func TestGuestServiceExecutableNativeLstatMissing(t *testing.T) {
	missing := filepath.Join(
		t.TempDir(),
		"missing",
	)

	actual, available, err := observeNativeGuestServicePath(
		t.Context(),
		missing,
	)

	if err != nil ||
		available ||
		actual != (guestServicePathMetadata{}) {
		t.Fatalf(
			"missing path: available=%v metadata=%+v error=%v",
			available,
			actual,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeDanglingLink(t *testing.T) {
	link := filepath.Join(
		t.TempDir(),
		"dangling",
	)

	if err := os.Symlink("missing-target", link); err != nil {
		t.Fatal(err)
	}

	actual, available, err := observeNativeGuestServicePath(
		t.Context(),
		link,
	)

	if err != nil ||
		!available ||
		actual.mode.Type() != fs.ModeSymlink {
		t.Fatalf(
			"dangling link: available=%v metadata=%+v error=%v",
			available,
			actual,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeLstatFailure(t *testing.T) {
	cause := errors.New("native metadata failure")

	actual, available, err := observeNativeGuestServicePathWith(
		t.Context(),
		"/fixture",
		func(string) (fs.FileInfo, error) {
			return nil, cause
		},
	)

	if available ||
		actual != (guestServicePathMetadata{}) ||
		!errors.Is(err, cause) {
		t.Fatalf(
			"metadata failure: available=%v metadata=%+v error=%v",
			available,
			actual,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeLstatMixedAbsence(t *testing.T) {
	cause := errors.New("unrelated metadata failure")

	actual, available, err := observeNativeGuestServicePathWith(
		t.Context(),
		"/fixture",
		func(string) (fs.FileInfo, error) {
			return nil, errors.Join(fs.ErrNotExist, cause)
		},
	)

	if available ||
		actual != (guestServicePathMetadata{}) ||
		!errors.Is(err, fs.ErrNotExist) ||
		!errors.Is(err, cause) {
		t.Fatalf(
			"mixed absence: available=%v metadata=%+v error=%v",
			available,
			actual,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeLstatInconsistentResult(t *testing.T) {
	actual, available, err := observeNativeGuestServicePathWith(
		t.Context(),
		"/fixture",
		func(string) (fs.FileInfo, error) {
			return nil, nil
		},
	)

	if available ||
		actual != (guestServicePathMetadata{}) ||
		!errors.Is(err, errGuestServiceExecutablesUnavailable) {
		t.Fatalf(
			"inconsistent metadata: available=%v metadata=%+v error=%v",
			available,
			actual,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeLstatCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	calls := 0

	actual, available, err := observeNativeGuestServicePathWith(
		ctx,
		"/fixture",
		func(string) (fs.FileInfo, error) {
			calls++

			return guestServiceNativeMetadataFixture(), nil
		},
	)

	if available ||
		actual != (guestServicePathMetadata{}) ||
		!errors.Is(err, context.Canceled) ||
		calls != 0 {
		t.Fatalf(
			"cancelled metadata: available=%v calls=%d error=%v",
			available,
			calls,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeLstatCombinedCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	cause := errors.New("native metadata interrupted")

	actual, available, err := observeNativeGuestServicePathWith(
		ctx,
		"/fixture",
		func(string) (fs.FileInfo, error) {
			cancel()

			return nil, cause
		},
	)

	if available ||
		actual != (guestServicePathMetadata{}) ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, cause) {
		t.Fatalf(
			"combined metadata failure: available=%v error=%v",
			available,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeReadlink(t *testing.T) {
	const target = "../native tools/fixture"

	link := filepath.Join(t.TempDir(), "link")

	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	actual, err := readNativeGuestServiceLink(
		t.Context(),
		link,
	)

	if err != nil || actual != target {
		t.Fatalf(
			"native readlink: actual=%q want=%q error=%v",
			actual,
			target,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeReadlinkFailure(t *testing.T) {
	cause := errors.New("native readlink failure")

	actual, err := readNativeGuestServiceLinkWith(
		t.Context(),
		"/fixture",
		func(string) (string, error) {
			return "partial-target", cause
		},
	)

	if actual != "" || !errors.Is(err, cause) {
		t.Fatalf(
			"readlink failure: actual=%q error=%v",
			actual,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeReadlinkCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	calls := 0

	actual, err := readNativeGuestServiceLinkWith(
		ctx,
		"/fixture",
		func(string) (string, error) {
			calls++

			return "target", nil
		},
	)

	if actual != "" ||
		!errors.Is(err, context.Canceled) ||
		calls != 0 {
		t.Fatalf(
			"cancelled readlink: actual=%q calls=%d error=%v",
			actual,
			calls,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeReadlinkCombinedCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	cause := errors.New("native readlink interrupted")

	actual, err := readNativeGuestServiceLinkWith(
		ctx,
		"/fixture",
		func(string) (string, error) {
			cancel()

			return "partial-target", cause
		},
	)

	if actual != "" ||
		!errors.Is(err, cause) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf(
			"combined readlink failure: actual=%q error=%v",
			actual,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeInvalidCandidate(t *testing.T) {
	available, err := inspectNativeGuestServiceExecutable(
		t.Context(),
		"/tmp/sudo",
	)

	if available ||
		!errors.Is(err, errGuestServiceExecutableUntrusted) {
		t.Fatalf(
			"invalid native candidate: available=%v error=%v",
			available,
			err,
		)
	}
}

func TestGuestServiceExecutableNativeResolutionCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	actual, err := resolveGuestServiceExecutables(ctx)

	assertGuestServiceExecutableFailure(
		t,
		actual,
		err,
		context.Canceled,
	)
}

func TestGuestServiceExecutableNativeInvalidDependencies(t *testing.T) {
	actual, available, err := observeNativeGuestServicePathWith(
		t.Context(),
		"/fixture",
		nil,
	)

	if available ||
		actual != (guestServicePathMetadata{}) ||
		!errors.Is(err, errGuestServiceExecutablesUnavailable) {
		t.Fatalf("invalid lstat dependency: %v", err)
	}

	target, err := readNativeGuestServiceLinkWith(
		t.Context(),
		"/fixture",
		nil,
	)

	if target != "" ||
		!errors.Is(err, errGuestServiceExecutablesUnavailable) {
		t.Fatalf("invalid readlink dependency: %v", err)
	}
}
