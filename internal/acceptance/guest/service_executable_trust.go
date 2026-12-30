package guest

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"strings"
	"unicode"
)

const (
	guestServicePathMaxSymlinks   = 40
	guestServicePathMaxBytes      = 4096
	guestServicePathMaxComponents = 256
)

// guestServicePathMetadata contains the independently observed
// ownership and mode of one filesystem component.
type guestServicePathMetadata struct {
	mode fs.FileMode
	uid  uint32
}

// guestServicePathOperations supplies native filesystem observations.
//
// lstat must inspect the named component without following its
// final symbolic link. A false result without error establishes
// absence. Any error prevents an absence classification.
//
// readlink returns the literal symbolic link target.
type guestServicePathOperations struct {
	lstat func(
		context.Context,
		string,
	) (guestServicePathMetadata, bool, error)

	readlink func(
		context.Context,
		string,
	) (string, error)
}

// guestServicePathWalk owns the resource budget of one complete
// executable inspection, including nested symbolic links.
type guestServicePathWalk struct {
	ctx        context.Context
	ops        guestServicePathOperations
	links      int
	components int
}

func validGuestServicePathCandidate(candidate string) bool {
	switch candidate {
	case "/run/wrappers/bin/sudo",
		"/usr/bin/sudo",
		"/bin/sudo",
		"/run/current-system/sw/bin/systemctl",
		"/usr/bin/systemctl",
		"/bin/systemctl":
		return true

	default:
		return false
	}
}

func validGuestServiceLinkTarget(target string) bool {
	return target != "" &&
		len(target) <= guestServicePathMaxBytes &&
		strings.IndexFunc(target, unicode.IsControl) == -1
}

func (metadata guestServicePathMetadata) trustedDirectory() bool {
	return metadata.uid == 0 &&
		metadata.mode.Type() == fs.ModeDir &&
		metadata.mode.Perm()&0o022 == 0 &&
		metadata.mode.Perm()&0o111 != 0
}

// trustedDirectoryAt preserves the ordinary directory trust contract.
// The exact Nix store root additionally supports its conventional
// root-owned sticky 1775 layout.
//
// The sticky directory protects existing root-owned entries against
// removal or replacement by unprivileged directory writers.
// Every subsequent component must independently satisfy its own
// ownership and permission requirements.
func (metadata guestServicePathMetadata) trustedDirectoryAt(
	value string,
) bool {
	if metadata.trustedDirectory() {
		return true
	}

	return value == "/nix/store" &&
		metadata.uid == 0 &&
		metadata.mode == (fs.ModeDir|fs.ModeSticky|0o775)
}

func (metadata guestServicePathMetadata) trustedExecutable() bool {
	return metadata.uid == 0 &&
		metadata.mode.IsRegular() &&
		metadata.mode.Perm()&0o022 == 0 &&
		metadata.mode.Perm()&0o111 != 0
}

func (walk *guestServicePathWalk) observe(
	value string,
) (guestServicePathMetadata, bool, error) {
	if err := walk.ctx.Err(); err != nil {
		return guestServicePathMetadata{}, false, err
	}

	metadata, available, err := walk.ops.lstat(
		walk.ctx,
		value,
	)

	if status := walk.ctx.Err(); err != nil || status != nil {
		return guestServicePathMetadata{},
			false,
			errors.Join(err, status)
	}

	return metadata, available, nil
}

func (walk *guestServicePathWalk) linkTarget(
	value string,
) (string, error) {
	if walk.links >= guestServicePathMaxSymlinks {
		return "", errGuestServiceExecutableUntrusted
	}

	if err := walk.ctx.Err(); err != nil {
		return "", err
	}

	walk.links++

	target, err := walk.ops.readlink(walk.ctx, value)

	if status := walk.ctx.Err(); err != nil || status != nil {
		return "", errors.Join(err, status)
	}

	if !validGuestServiceLinkTarget(target) {
		return "", errGuestServiceExecutableUntrusted
	}

	return target, nil
}

// follow resolves a link relative to its containing directory.
// Every component of the target is required to exist.
func (walk *guestServicePathWalk) follow(
	directory string,
	value string,
	requireDirectory bool,
	remainingBytes int,
) (string, error) {
	target, err := walk.linkTarget(value)
	if err != nil {
		return "", err
	}

	if strings.HasPrefix(target, "/") {
		directory = "/"
		target = strings.TrimLeft(target, "/")
	}

	resolved, available, err := walk.resolve(
		directory,
		target,
		requireDirectory,
		remainingBytes,
	)
	if err != nil {
		return "", err
	}

	if !available {
		return "", errGuestServiceExecutableUntrusted
	}

	return resolved, nil
}

// component validates one observed component before traversal
// continues. A symbolic link is resolved with the same budget.
func (walk *guestServicePathWalk) component(
	directory string,
	name string,
	requireDirectory bool,
	remainingBytes int,
) (string, bool, error) {
	value := path.Join(directory, name)

	if len(value)+remainingBytes > guestServicePathMaxBytes {
		return "", false, errGuestServiceExecutableUntrusted
	}

	metadata, available, err := walk.observe(value)
	if err != nil || !available {
		return "", false, err
	}

	if metadata.mode.Type() == fs.ModeSymlink {
		if metadata.uid != 0 {
			return "", false, errGuestServiceExecutableUntrusted
		}

		resolved, err := walk.follow(
			directory,
			value,
			requireDirectory,
			remainingBytes,
		)

		return resolved, err == nil, err
	}

	if requireDirectory {
		if !metadata.trustedDirectoryAt(value) {
			return "", false, errGuestServiceExecutableUntrusted
		}
	} else if !metadata.trustedExecutable() {
		return "", false, errGuestServiceExecutableUntrusted
	}

	return value, true, nil
}

// resolve processes the literal target in filesystem order.
// Parent references are applied only after preceding components
// have been individually inspected.
//
// Recursion is limited by the shared symbolic link budget.
func (walk *guestServicePathWalk) resolve(
	directory string,
	pending string,
	requireDirectory bool,
	remainingBytes int,
) (string, bool, error) {
	prefixBytes := len(directory)

	if directory != "/" && pending != "" {
		prefixBytes++
	}

	if prefixBytes+len(pending)+remainingBytes > guestServicePathMaxBytes {
		return "", false, errGuestServiceExecutableUntrusted
	}

	for pending != "" {
		if err := walk.ctx.Err(); err != nil {
			return "", false, err
		}

		name, rest, more := strings.Cut(pending, "/")
		pending = rest

		if name == "" {
			continue
		}

		if walk.components >= guestServicePathMaxComponents {
			return "", false, errGuestServiceExecutableUntrusted
		}

		walk.components++

		switch name {
		case ".":
			continue

		case "..":
			directory = path.Dir(directory)
			continue
		}

		tailBytes := remainingBytes

		if more {
			tailBytes += 1 + len(rest)
		}

		resolved, available, err := walk.component(
			directory,
			name,
			more || requireDirectory,
			tailBytes,
		)
		if err != nil || !available {
			return "", false, err
		}

		if !more {
			return resolved, true, nil
		}

		directory = resolved
	}

	// An empty target remainder, a trailing separator or a
	// terminal dot component denotes a directory.
	if !requireDirectory {
		return "", false, errGuestServiceExecutableUntrusted
	}

	return directory, true, nil
}

// inspectGuestServiceExecutableWith verifies the filesystem
// provenance of an executable candidate.
//
// The caller retains the original invocation path.
func inspectGuestServiceExecutableWith(
	ctx context.Context,
	candidate string,
	ops guestServicePathOperations,
) (bool, error) {
	if ctx == nil || ops.lstat == nil || ops.readlink == nil {
		return false, errGuestServiceExecutablesUnavailable
	}

	if !validGuestServicePathCandidate(candidate) {
		return false, errGuestServiceExecutableUntrusted
	}

	walk := guestServicePathWalk{
		ctx: ctx,
		ops: ops,
	}

	root, available, err := walk.observe("/")
	if err != nil {
		return false, err
	}

	if !available || !root.trustedDirectory() {
		return false, errGuestServiceExecutableUntrusted
	}

	_, available, err = walk.resolve(
		"/",
		strings.TrimPrefix(candidate, "/"),
		false,
		0,
	)

	if status := ctx.Err(); err != nil || status != nil {
		return false, errors.Join(err, status)
	}

	return available, nil
}
