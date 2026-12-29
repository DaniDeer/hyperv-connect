package guest

import (
	"context"
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"
)

type guestServicePathTestFS struct {
	entries   map[string]guestServicePathMetadata
	links     map[string]string
	statError map[string]error
	linkError map[string]error
	statCalls []string
	linkCalls []string
}

func guestServicePathTestDirectory() guestServicePathMetadata {
	return guestServicePathMetadata{
		mode: fs.ModeDir | 0o755,
		uid:  0,
	}
}

func guestServicePathTestExecutable() guestServicePathMetadata {
	return guestServicePathMetadata{
		mode: 0o755,
		uid:  0,
	}
}

func guestServicePathTestSymlink() guestServicePathMetadata {
	return guestServicePathMetadata{
		mode: fs.ModeSymlink | 0o777,
		uid:  0,
	}
}

func newGuestServicePathTestFS() *guestServicePathTestFS {
	return &guestServicePathTestFS{
		entries: map[string]guestServicePathMetadata{
			"/":             guestServicePathTestDirectory(),
			"/usr":          guestServicePathTestDirectory(),
			"/usr/bin":      guestServicePathTestDirectory(),
			"/usr/bin/sudo": guestServicePathTestExecutable(),
		},
		links:     make(map[string]string),
		statError: make(map[string]error),
		linkError: make(map[string]error),
	}
}

func (fixture *guestServicePathTestFS) operations() guestServicePathOperations {
	return guestServicePathOperations{
		lstat: func(
			_ context.Context,
			value string,
		) (guestServicePathMetadata, bool, error) {
			fixture.statCalls = append(
				fixture.statCalls,
				value,
			)

			entry, available := fixture.entries[value]

			return entry, available, fixture.statError[value]
		},
		readlink: func(
			_ context.Context,
			value string,
		) (string, error) {
			fixture.linkCalls = append(
				fixture.linkCalls,
				value,
			)

			if err := fixture.linkError[value]; err != nil {
				return "", err
			}

			target, available := fixture.links[value]
			if !available {
				return "", errors.New("missing fixture symlink")
			}

			return target, nil
		},
	}
}

func assertGuestServicePathAvailable(
	t *testing.T,
	fixture *guestServicePathTestFS,
	candidate string,
) {
	t.Helper()

	available, err := inspectGuestServiceExecutableWith(
		t.Context(),
		candidate,
		fixture.operations(),
	)

	if !available || err != nil {
		t.Fatalf(
			"trusted executable rejected: available=%v error=%v",
			available,
			err,
		)
	}
}

func assertGuestServicePathAbsent(
	t *testing.T,
	fixture *guestServicePathTestFS,
	candidate string,
) {
	t.Helper()

	available, err := inspectGuestServiceExecutableWith(
		t.Context(),
		candidate,
		fixture.operations(),
	)

	if available || err != nil {
		t.Fatalf(
			"unexpected absence classification: available=%v error=%v",
			available,
			err,
		)
	}
}

func assertGuestServicePathUntrusted(
	t *testing.T,
	fixture *guestServicePathTestFS,
	candidate string,
) {
	t.Helper()

	available, err := inspectGuestServiceExecutableWith(
		t.Context(),
		candidate,
		fixture.operations(),
	)

	if available || !errors.Is(
		err,
		errGuestServiceExecutableUntrusted,
	) {
		t.Fatalf(
			"unexpected trust classification: available=%v error=%v",
			available,
			err,
		)
	}
}

func TestGuestServiceExecutablePathContract(t *testing.T) {
	if guestServicePathMaxSymlinks != 40 ||
		guestServicePathMaxBytes != 4096 ||
		guestServicePathMaxComponents != 256 {
		t.Fatal("executable path resource contract changed")
	}
}

func TestGuestServiceExecutablePathDirect(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	assertGuestServicePathAvailable(
		t,
		fixture,
		"/usr/bin/sudo",
	)

	expected := []string{
		"/",
		"/usr",
		"/usr/bin",
		"/usr/bin/sudo",
	}

	if !reflect.DeepEqual(fixture.statCalls, expected) {
		t.Fatalf("unexpected traversal: %q", fixture.statCalls)
	}

	if len(fixture.linkCalls) != 0 {
		t.Fatal("direct path unexpectedly resolved a symlink")
	}
}

func TestGuestServiceExecutablePathAbsoluteLink(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	fixture.entries["/usr/bin/sudo"] = guestServicePathTestSymlink()
	fixture.links["/usr/bin/sudo"] = "/nix/store/example/bin/sudo"

	for _, directory := range []string{
		"/nix",
		"/nix/store",
		"/nix/store/example",
		"/nix/store/example/bin",
	} {
		fixture.entries[directory] = guestServicePathTestDirectory()
	}

	fixture.entries["/nix/store/example/bin/sudo"] =
		guestServicePathTestExecutable()

	assertGuestServicePathAvailable(
		t,
		fixture,
		"/usr/bin/sudo",
	)

	if !reflect.DeepEqual(
		fixture.linkCalls,
		[]string{"/usr/bin/sudo"},
	) {
		t.Fatalf("unexpected symlink traversal: %q", fixture.linkCalls)
	}
}

func TestGuestServiceExecutablePathRelativeLink(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	fixture.entries["/usr/bin/sudo"] = guestServicePathTestSymlink()
	fixture.links["/usr/bin/sudo"] = "../libexec/sudo-wrapper"

	fixture.entries["/usr/libexec"] =
		guestServicePathTestDirectory()

	fixture.entries["/usr/libexec/sudo-wrapper"] =
		guestServicePathTestExecutable()

	assertGuestServicePathAvailable(
		t,
		fixture,
		"/usr/bin/sudo",
	)
}

func TestGuestServiceExecutablePathDirectoryLink(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	fixture.entries["/bin"] = guestServicePathTestSymlink()
	fixture.links["/bin"] = "usr/bin"

	assertGuestServicePathAvailable(
		t,
		fixture,
		"/bin/sudo",
	)

	if !reflect.DeepEqual(
		fixture.linkCalls,
		[]string{"/bin"},
	) {
		t.Fatalf("unexpected directory link traversal: %q", fixture.linkCalls)
	}
}

func TestGuestServiceExecutablePathMissingCandidate(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	delete(fixture.entries, "/usr/bin/sudo")

	assertGuestServicePathAbsent(
		t,
		fixture,
		"/usr/bin/sudo",
	)

	expected := []string{
		"/",
		"/usr",
		"/usr/bin",
		"/usr/bin/sudo",
	}

	if !reflect.DeepEqual(fixture.statCalls, expected) {
		t.Fatalf("unexpected absent path traversal: %q", fixture.statCalls)
	}
}

func TestGuestServiceExecutablePathMissingAfterDirectoryLink(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	fixture.entries["/bin"] = guestServicePathTestSymlink()
	fixture.links["/bin"] = "usr/bin"

	delete(fixture.entries, "/usr/bin/sudo")

	assertGuestServicePathAbsent(
		t,
		fixture,
		"/bin/sudo",
	)
}

func TestGuestServiceExecutablePathUntrustedMetadata(t *testing.T) {
	tests := []struct {
		name  string
		value string
		entry guestServicePathMetadata
	}{
		{
			name:  "untrusted root",
			value: "/",
			entry: guestServicePathMetadata{
				mode: fs.ModeDir | 0o755,
				uid:  1000,
			},
		},
		{
			name:  "untrusted parent owner",
			value: "/usr/bin",
			entry: guestServicePathMetadata{
				mode: fs.ModeDir | 0o755,
				uid:  1000,
			},
		},
		{
			name:  "group writable directory",
			value: "/usr/bin",
			entry: guestServicePathMetadata{
				mode: fs.ModeDir | 0o775,
			},
		},
		{
			name:  "world writable directory",
			value: "/usr",
			entry: guestServicePathMetadata{
				mode: fs.ModeDir | 0o777,
			},
		},
		{
			name:  "non directory parent",
			value: "/usr/bin",
			entry: guestServicePathTestExecutable(),
		},
		{
			name:  "non root executable",
			value: "/usr/bin/sudo",
			entry: guestServicePathMetadata{
				mode: 0o755,
				uid:  1000,
			},
		},
		{
			name:  "group writable executable",
			value: "/usr/bin/sudo",
			entry: guestServicePathMetadata{
				mode: 0o775,
			},
		},
		{
			name:  "world writable executable",
			value: "/usr/bin/sudo",
			entry: guestServicePathMetadata{
				mode: 0o757,
			},
		},
		{
			name:  "non executable file",
			value: "/usr/bin/sudo",
			entry: guestServicePathMetadata{
				mode: 0o644,
			},
		},
		{
			name:  "directory executable",
			value: "/usr/bin/sudo",
			entry: guestServicePathTestDirectory(),
		},
		{
			name:  "named pipe",
			value: "/usr/bin/sudo",
			entry: guestServicePathMetadata{
				mode: fs.ModeNamedPipe | 0o755,
			},
		},
		{
			name:  "untrusted symlink owner",
			value: "/usr/bin/sudo",
			entry: guestServicePathMetadata{
				mode: fs.ModeSymlink | 0o777,
				uid:  1000,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newGuestServicePathTestFS()

			fixture.entries[test.value] = test.entry

			assertGuestServicePathUntrusted(
				t,
				fixture,
				"/usr/bin/sudo",
			)

			if len(fixture.linkCalls) != 0 {
				t.Fatal("untrusted component was followed")
			}
		})
	}
}

func TestGuestServiceExecutablePathDanglingLink(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	fixture.entries["/usr/bin/sudo"] = guestServicePathTestSymlink()
	fixture.links["/usr/bin/sudo"] = "/usr/bin/missing-sudo"

	assertGuestServicePathUntrusted(
		t,
		fixture,
		"/usr/bin/sudo",
	)
}

func TestGuestServiceExecutablePathInvalidLinkTarget(t *testing.T) {
	for _, target := range []string{
		"",
		"/usr/bin/sudo\x00",
		"/usr/\nbin/sudo",
		strings.Repeat("x", 4097),
	} {
		fixture := newGuestServicePathTestFS()

		fixture.entries["/usr/bin/sudo"] =
			guestServicePathTestSymlink()

		fixture.links["/usr/bin/sudo"] = target

		assertGuestServicePathUntrusted(
			t,
			fixture,
			"/usr/bin/sudo",
		)
	}
}

func TestGuestServiceExecutablePathSymlinkCycle(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	fixture.entries["/usr/bin/sudo"] = guestServicePathTestSymlink()
	fixture.entries["/usr/bin/other"] = guestServicePathTestSymlink()

	fixture.links["/usr/bin/sudo"] = "other"
	fixture.links["/usr/bin/other"] = "sudo"

	assertGuestServicePathUntrusted(
		t,
		fixture,
		"/usr/bin/sudo",
	)

	if len(fixture.linkCalls) == 0 ||
		len(fixture.linkCalls) > 40 {
		t.Fatalf(
			"symlink traversal exceeded contract: %d",
			len(fixture.linkCalls),
		)
	}
}

func TestGuestServiceExecutablePathInspectionFailure(t *testing.T) {
	cause := errors.New("filesystem inspection failed")

	t.Run("metadata", func(t *testing.T) {
		fixture := newGuestServicePathTestFS()

		fixture.statError["/usr/bin"] = cause

		available, err := inspectGuestServiceExecutableWith(
			t.Context(),
			"/usr/bin/sudo",
			fixture.operations(),
		)

		if available || !errors.Is(err, cause) {
			t.Fatalf(
				"metadata error lost: available=%v error=%v",
				available,
				err,
			)
		}
	})

	t.Run("readlink", func(t *testing.T) {
		fixture := newGuestServicePathTestFS()

		fixture.entries["/usr/bin/sudo"] =
			guestServicePathTestSymlink()

		fixture.linkError["/usr/bin/sudo"] = cause

		available, err := inspectGuestServiceExecutableWith(
			t.Context(),
			"/usr/bin/sudo",
			fixture.operations(),
		)

		if available || !errors.Is(err, cause) {
			t.Fatalf(
				"readlink error lost: available=%v error=%v",
				available,
				err,
			)
		}
	})
}

func TestGuestServiceExecutablePathCancellation(t *testing.T) {
	t.Run("before inspection", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		fixture := newGuestServicePathTestFS()

		available, err := inspectGuestServiceExecutableWith(
			ctx,
			"/usr/bin/sudo",
			fixture.operations(),
		)

		if available || !errors.Is(err, context.Canceled) {
			t.Fatalf(
				"cancellation lost: available=%v error=%v",
				available,
				err,
			)
		}

		if len(fixture.statCalls) != 0 {
			t.Fatal("cancelled observation accessed filesystem")
		}
	})

	t.Run("during inspection", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		cause := errors.New("interrupted metadata")

		fixture := newGuestServicePathTestFS()
		ops := fixture.operations()

		calls := 0

		ops.lstat = func(
			_ context.Context,
			_ string,
		) (guestServicePathMetadata, bool, error) {
			calls++

			cancel()

			return guestServicePathMetadata{}, false, cause
		}

		available, err := inspectGuestServiceExecutableWith(
			ctx,
			"/usr/bin/sudo",
			ops,
		)

		if available ||
			!errors.Is(err, context.Canceled) ||
			!errors.Is(err, cause) {
			t.Fatalf(
				"combined error lost: available=%v error=%v",
				available,
				err,
			)
		}

		if calls != 1 {
			t.Fatalf("unexpected cancelled inspection count: %d", calls)
		}
	})
}

func TestGuestServiceExecutablePathInvalidCandidate(t *testing.T) {
	for _, candidate := range []string{
		"",
		"sudo",
		"/usr/bin/../bin/sudo",
		"/usr//bin/sudo",
		"/usr/bin/sudo/",
		"/usr/bin/sh",
		"/usr/bin/sudo\x00",
	} {
		fixture := newGuestServicePathTestFS()

		assertGuestServicePathUntrusted(
			t,
			fixture,
			candidate,
		)

		if len(fixture.statCalls) != 0 ||
			len(fixture.linkCalls) != 0 {
			t.Fatal("invalid candidate accessed filesystem")
		}
	}
}

func TestGuestServiceExecutablePathInvalidDependencies(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	operations := []guestServicePathOperations{
		{},
		{lstat: fixture.operations().lstat},
		{readlink: fixture.operations().readlink},
	}

	for _, ops := range operations {
		available, err := inspectGuestServiceExecutableWith(
			t.Context(),
			"/usr/bin/sudo",
			ops,
		)

		if available || !errors.Is(
			err,
			errGuestServiceExecutablesUnavailable,
		) {
			t.Fatalf(
				"invalid dependencies: available=%v error=%v",
				available,
				err,
			)
		}
	}

	available, err := inspectGuestServiceExecutableWith(
		nil, //nolint:staticcheck // Explicit invalid-context regression.
		"/usr/bin/sudo",
		fixture.operations(),
	)

	if available || !errors.Is(
		err,
		errGuestServiceExecutablesUnavailable,
	) {
		t.Fatalf(
			"invalid context: available=%v error=%v",
			available,
			err,
		)
	}

	if len(fixture.statCalls) != 0 {
		t.Fatal("invalid dependencies accessed filesystem")
	}
}
