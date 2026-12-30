package guest

import (
	"context"
	"errors"
	"io/fs"
	"testing"
)

func TestGuestServiceExecutableNixStoreBoundaryOrdinaryPermissions(t *testing.T) {
	fixture := newGuestNixStoreTrustFixture()

	fixture.entries["/nix/store"] =
		guestServicePathTestDirectory()

	assertGuestServicePathAvailable(
		t,
		fixture,
		guestNixStoreSystemctlCandidate,
	)
}

func TestGuestServiceExecutableNixStoreBoundaryNestedStickyDirectory(t *testing.T) {
	fixture := newGuestNixStoreTrustFixture()

	fixture.entries["/nix/store/example-system"] =
		guestServicePathMetadata{
			mode: fs.ModeDir | fs.ModeSticky | 0o775,
			uid:  0,
		}

	assertGuestServicePathUntrusted(
		t,
		fixture,
		guestNixStoreSystemctlCandidate,
	)
}

func TestGuestServiceExecutableNixStoreBoundarySimilarPath(t *testing.T) {
	fixture := newGuestNixStoreTrustFixture()

	fixture.entries["/nix/store-shadow"] =
		fixture.entries["/nix/store"]

	fixture.entries["/nix/store-shadow/example-system"] =
		guestServicePathTestDirectory()

	fixture.links["/run/current-system"] =
		"/nix/store-shadow/example-system"

	assertGuestServicePathUntrusted(
		t,
		fixture,
		guestNixStoreSystemctlCandidate,
	)
}

func TestGuestServiceExecutableNixStoreBoundaryRedirectedRoot(t *testing.T) {
	fixture := newGuestNixStoreTrustFixture()

	fixture.entries["/nix/store-shadow"] =
		fixture.entries["/nix/store"]

	fixture.entries["/nix/store"] =
		guestServicePathTestSymlink()

	fixture.links["/nix/store"] = "/nix/store-shadow"

	assertGuestServicePathUntrusted(
		t,
		fixture,
		guestNixStoreSystemctlCandidate,
	)
}

func TestGuestServiceExecutableNixStoreBoundaryForeignStoreEntry(t *testing.T) {
	fixture := newGuestNixStoreTrustFixture()

	fixture.entries["/nix/store/example-system"] =
		guestServicePathMetadata{
			mode: fs.ModeSymlink | 0o777,
			uid:  1000,
		}

	fixture.links["/nix/store/example-system"] =
		"/nix/store/example-system-path"

	assertGuestServicePathUntrusted(
		t,
		fixture,
		guestNixStoreSystemctlCandidate,
	)
}

func TestGuestServiceExecutableNixStoreBoundarySpecialPermissions(t *testing.T) {
	for _, mode := range []fs.FileMode{
		fs.ModeDir | fs.ModeSticky | fs.ModeSetgid | 0o775,
		fs.ModeDir | fs.ModeSticky | fs.ModeSetuid | 0o775,
		fs.ModeDir | fs.ModeSticky | 0o773,
	} {
		fixture := newGuestNixStoreTrustFixture()

		fixture.entries["/nix/store"] =
			guestServicePathMetadata{
				mode: mode,
				uid:  0,
			}

		assertGuestServicePathUntrusted(
			t,
			fixture,
			guestNixStoreSystemctlCandidate,
		)
	}
}

func TestGuestServiceExecutableNixStoreBoundaryNoFallback(t *testing.T) {
	for _, missing := range []bool{false, true} {
		fixture := newGuestNixStoreTrustFixture()

		fixture.entries["/usr/bin/systemctl"] =
			guestServicePathTestExecutable()

		if missing {
			delete(
				fixture.entries,
				"/nix/store/example-system",
			)
		} else {
			fixture.entries["/nix/store/example-system"] =
				guestServicePathMetadata{
					mode: fs.ModeDir | 0o775,
					uid:  1000,
				}
		}

		executables, err := resolveGuestServiceExecutablesWith(
			t.Context(),
			func(
				ctx context.Context,
				candidate string,
			) (bool, error) {
				return inspectGuestServiceExecutableWith(
					ctx,
					candidate,
					fixture.operations(),
				)
			},
		)

		if executables != (guestServiceExecutables{}) ||
			!errors.Is(err, errGuestServiceExecutableUntrusted) {
			t.Fatalf("unsafe store resolution: %v", err)
		}

		for _, path := range fixture.statCalls {
			if path == "/usr/bin/systemctl" {
				t.Fatal("fallback after untrusted store resolution")
			}
		}
	}
}
