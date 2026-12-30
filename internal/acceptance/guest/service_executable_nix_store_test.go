package guest

import (
	"io/fs"
	"testing"
)

const guestNixStoreSystemctlCandidate = "/run/current-system/sw/bin/systemctl"

func newGuestNixStoreTrustFixture() *guestServicePathTestFS {
	fixture := newGuestServicePathTestFS()

	for _, directory := range []string{
		"/run",
		"/nix",
	} {
		fixture.entries[directory] =
			guestServicePathTestDirectory()
	}

	fixture.entries["/nix/store"] =
		guestServicePathMetadata{
			mode: fs.ModeDir | fs.ModeSticky | 0o775,
			uid:  0,
		}

	for _, directory := range []string{
		"/nix/store/example-system",
		"/nix/store/example-system-path",
		"/nix/store/example-system-path/bin",
		"/nix/store/example-systemd",
		"/nix/store/example-systemd/bin",
	} {
		fixture.entries[directory] =
			guestServicePathMetadata{
				mode: fs.ModeDir | 0o555,
				uid:  0,
			}
	}

	fixture.entries["/run/current-system"] =
		guestServicePathTestSymlink()

	fixture.links["/run/current-system"] =
		"/nix/store/example-system"

	fixture.entries["/nix/store/example-system/sw"] =
		guestServicePathTestSymlink()

	fixture.links["/nix/store/example-system/sw"] =
		"/nix/store/example-system-path"

	fixture.entries["/nix/store/example-system-path/bin/systemctl"] =
		guestServicePathTestSymlink()

	fixture.links["/nix/store/example-system-path/bin/systemctl"] =
		"/nix/store/example-systemd/bin/systemctl"

	fixture.entries["/nix/store/example-systemd/bin/systemctl"] =
		guestServicePathMetadata{
			mode: 0o555,
			uid:  0,
		}

	return fixture
}

func TestGuestServiceExecutableNixStoreTrusted(t *testing.T) {
	fixture := newGuestNixStoreTrustFixture()

	assertGuestServicePathAvailable(
		t,
		fixture,
		guestNixStoreSystemctlCandidate,
	)
}

func TestGuestServiceExecutableNixStoreUnsafeRoot(t *testing.T) {
	for _, test := range []struct {
		name string
		mode fs.FileMode
		uid  uint32
	}{
		{
			name: "missing sticky bit",
			mode: fs.ModeDir | 0o775,
		},
		{
			name: "world writable",
			mode: fs.ModeDir | fs.ModeSticky | 0o777,
		},
		{
			name: "foreign owner",
			mode: fs.ModeDir | fs.ModeSticky | 0o775,
			uid:  1000,
		},
		{
			name: "not traversable",
			mode: fs.ModeDir | fs.ModeSticky | 0o664,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newGuestNixStoreTrustFixture()

			fixture.entries["/nix/store"] =
				guestServicePathMetadata{
					mode: test.mode,
					uid:  test.uid,
				}

			assertGuestServicePathUntrusted(
				t,
				fixture,
				guestNixStoreSystemctlCandidate,
			)
		})
	}
}

func TestGuestServiceExecutableNixStoreUnsafeDescendants(t *testing.T) {
	for _, test := range []struct {
		name string
		path string
		mode fs.FileMode
		uid  uint32
	}{
		{
			name: "group writable directory",
			path: "/nix/store/example-system",
			mode: fs.ModeDir | 0o775,
		},
		{
			name: "foreign directory owner",
			path: "/nix/store/example-system-path",
			mode: fs.ModeDir | 0o555,
			uid:  1000,
		},
		{
			name: "foreign symlink owner",
			path: "/nix/store/example-system/sw",
			mode: fs.ModeSymlink | 0o777,
			uid:  1000,
		},
		{
			name: "writable executable",
			path: "/nix/store/example-systemd/bin/systemctl",
			mode: 0o775,
		},
		{
			name: "foreign executable owner",
			path: "/nix/store/example-systemd/bin/systemctl",
			mode: 0o555,
			uid:  1000,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newGuestNixStoreTrustFixture()

			fixture.entries[test.path] =
				guestServicePathMetadata{
					mode: test.mode,
					uid:  test.uid,
				}

			assertGuestServicePathUntrusted(
				t,
				fixture,
				guestNixStoreSystemctlCandidate,
			)
		})
	}
}

func TestGuestServiceExecutableNixStoreExceptionIsolation(t *testing.T) {
	fixture := newGuestServicePathTestFS()

	fixture.entries["/usr/bin"] =
		guestServicePathMetadata{
			mode: fs.ModeDir | fs.ModeSticky | 0o775,
			uid:  0,
		}

	assertGuestServicePathUntrusted(
		t,
		fixture,
		"/usr/bin/sudo",
	)
}
