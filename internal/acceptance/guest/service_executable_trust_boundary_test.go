package guest

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"
)

func TestGuestServiceExecutablePathSetuidWrapper(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	fixture.entries["/run"] = guestServicePathTestDirectory()
	fixture.entries["/run/wrappers"] = guestServicePathTestDirectory()
	fixture.entries["/run/wrappers/bin"] = guestServicePathTestDirectory()

	fixture.entries["/run/wrappers/bin/sudo"] =
		guestServicePathMetadata{
			mode: fs.ModeSetuid | 0o755,
		}

	assertGuestServicePathAvailable(
		t,
		fixture,
		"/run/wrappers/bin/sudo",
	)
}

func TestGuestServiceExecutablePathNixOSSystemctl(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	for _, directory := range []string{
		"/run",
		"/nix",
		"/nix/store",
		"/nix/store/example-system",
		"/nix/store/example-packages",
		"/nix/store/example-packages/bin",
		"/nix/store/example-systemd",
		"/nix/store/example-systemd/bin",
	} {
		fixture.entries[directory] = guestServicePathTestDirectory()
	}

	fixture.entries["/run/current-system"] =
		guestServicePathTestSymlink()

	fixture.links["/run/current-system"] =
		"/nix/store/example-system"

	fixture.entries["/nix/store/example-system/sw"] =
		guestServicePathTestSymlink()

	fixture.links["/nix/store/example-system/sw"] =
		"../example-packages"

	fixture.entries["/nix/store/example-packages/bin/systemctl"] =
		guestServicePathTestSymlink()

	fixture.links["/nix/store/example-packages/bin/systemctl"] =
		"../../example-systemd/bin/systemctl"

	fixture.entries["/nix/store/example-systemd/bin/systemctl"] =
		guestServicePathTestExecutable()

	assertGuestServicePathAvailable(
		t,
		fixture,
		"/run/current-system/sw/bin/systemctl",
	)

	if len(fixture.linkCalls) != 3 {
		t.Fatalf("unexpected link count: %d", len(fixture.linkCalls))
	}
}

func TestGuestServiceExecutablePathUnsafeParentBeforeDotDot(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	fixture.entries["/usr/bin/sudo"] =
		guestServicePathTestSymlink()

	fixture.links["/usr/bin/sudo"] =
		"unsafe/../trusted"

	fixture.entries["/usr/bin/unsafe"] =
		guestServicePathMetadata{
			mode: fs.ModeDir | 0o777,
			uid:  1000,
		}

	fixture.entries["/usr/bin/trusted"] =
		guestServicePathTestExecutable()

	assertGuestServicePathUntrusted(
		t,
		fixture,
		"/usr/bin/sudo",
	)
}

func TestGuestServiceExecutablePathDotComponents(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	fixture.entries["/usr/bin/sudo"] =
		guestServicePathTestSymlink()

	fixture.links["/usr/bin/sudo"] =
		"./subdirectory/.././wrapper"

	fixture.entries["/usr/bin/subdirectory"] =
		guestServicePathTestDirectory()

	fixture.entries["/usr/bin/wrapper"] =
		guestServicePathTestExecutable()

	assertGuestServicePathAvailable(
		t,
		fixture,
		"/usr/bin/sudo",
	)
}

func TestGuestServiceExecutablePathSymlinkLimit(t *testing.T) {
	for _, count := range []int{40, 41} {
		fixture := newGuestServicePathTestFS()

		current := "/usr/bin/sudo"

		for index := range count {
			next := fmt.Sprintf("link-%d", index)

			fixture.entries[current] =
				guestServicePathTestSymlink()

			fixture.links[current] = next

			current = "/usr/bin/" + next
		}

		fixture.entries[current] =
			guestServicePathTestExecutable()

		if count == 40 {
			assertGuestServicePathAvailable(
				t,
				fixture,
				"/usr/bin/sudo",
			)
		} else {
			assertGuestServicePathUntrusted(
				t,
				fixture,
				"/usr/bin/sudo",
			)
		}

		if len(fixture.linkCalls) != 40 {
			t.Fatalf(
				"unexpected link observation count: %d",
				len(fixture.linkCalls),
			)
		}
	}
}

func TestGuestServiceExecutablePathComponentLimit(t *testing.T) {
	for _, count := range []int{252, 253} {
		fixture := newGuestServicePathTestFS()

		fixture.entries["/usr/bin/sudo"] =
			guestServicePathTestSymlink()

		fixture.links["/usr/bin/sudo"] =
			strings.Repeat("./", count) + "wrapper"

		fixture.entries["/usr/bin/wrapper"] =
			guestServicePathTestExecutable()

		if count == 252 {
			assertGuestServicePathAvailable(
				t,
				fixture,
				"/usr/bin/sudo",
			)
		} else {
			assertGuestServicePathUntrusted(
				t,
				fixture,
				"/usr/bin/sudo",
			)
		}
	}
}

func TestGuestServiceExecutablePathExpandedSize(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	fixture.entries["/usr/bin/sudo"] =
		guestServicePathTestSymlink()

	fixture.links["/usr/bin/sudo"] =
		strings.Repeat("x", 4096)

	assertGuestServicePathUntrusted(
		t,
		fixture,
		"/usr/bin/sudo",
	)
}

func TestGuestServiceExecutablePathDirectoryTargets(t *testing.T) {
	for _, target := range []string{
		"/",
		".",
		"..",
		"/usr/bin/",
		"/usr/bin/wrapper/",
		"/usr/bin/wrapper/.",
	} {
		fixture := newGuestServicePathTestFS()

		fixture.entries["/usr/bin/sudo"] =
			guestServicePathTestSymlink()

		fixture.entries["/usr/bin/wrapper"] =
			guestServicePathTestExecutable()

		fixture.links["/usr/bin/sudo"] = target

		assertGuestServicePathUntrusted(
			t,
			fixture,
			"/usr/bin/sudo",
		)
	}
}

func TestGuestServiceExecutablePathDanglingDirectoryLink(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	fixture.entries["/bin"] = guestServicePathTestSymlink()
	fixture.links["/bin"] = "/missing/bin"

	assertGuestServicePathUntrusted(
		t,
		fixture,
		"/bin/sudo",
	)
}

func TestGuestServiceExecutablePathMissingRoot(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	delete(fixture.entries, "/")

	assertGuestServicePathUntrusted(
		t,
		fixture,
		"/usr/bin/sudo",
	)
}

func TestGuestServiceExecutablePathRestrictedCandidates(t *testing.T) {
	for _, candidate := range []string{
		"/tmp/sudo",
		"/opt/tools/systemctl",
		"/home/example/bin/sudo",
		"/usr/local/bin/systemctl",
	} {
		fixture := newGuestServicePathTestFS()

		assertGuestServicePathUntrusted(
			t,
			fixture,
			candidate,
		)

		if len(fixture.statCalls) != 0 {
			t.Fatal("unapproved candidate triggered inspection")
		}
	}
}

func TestGuestServiceExecutablePathCancelledReadlink(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	fixture := newGuestServicePathTestFS()

	fixture.entries["/usr/bin/sudo"] =
		guestServicePathTestSymlink()

	ops := fixture.operations()

	cause := errors.New("interrupted link inspection")

	ops.readlink = func(
		_ context.Context,
		_ string,
	) (string, error) {
		cancel()

		return "", cause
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
			"combined readlink failure lost: available=%v error=%v",
			available,
			err,
		)
	}
}

func TestGuestServiceExecutablePathExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	fixture := newGuestServicePathTestFS()

	available, err := inspectGuestServiceExecutableWith(
		ctx,
		"/usr/bin/sudo",
		fixture.operations(),
	)

	if available || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf(
			"unexpected expired inspection: available=%v error=%v",
			available,
			err,
		)
	}

	if len(fixture.statCalls) != 0 {
		t.Fatal("expired observation accessed filesystem")
	}
}
