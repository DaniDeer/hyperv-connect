//go:build linux

package guest

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"syscall"
)

type guestServiceNativeLstat func(
	string,
) (fs.FileInfo, error)

type guestServiceNativeReadlink func(
	string,
) (string, error)

// nativeGuestServicePathMetadata converts native Linux
// file metadata into the portable executable trust contract.
func nativeGuestServicePathMetadata(
	info fs.FileInfo,
) (guestServicePathMetadata, error) {
	if info == nil {
		return guestServicePathMetadata{},
			errGuestServiceExecutablesUnavailable
	}

	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat == nil {
		return guestServicePathMetadata{},
			errGuestServiceExecutablesUnavailable
	}

	return guestServicePathMetadata{
		mode: info.Mode(),
		uid:  stat.Uid,
	}, nil
}

// observeNativeGuestServicePath observes a filesystem
// component without following its final symbolic link.
func observeNativeGuestServicePath(
	ctx context.Context,
	value string,
) (guestServicePathMetadata, bool, error) {
	return observeNativeGuestServicePathWith(
		ctx,
		value,
		os.Lstat,
	)
}

func observeNativeGuestServicePathWith(
	ctx context.Context,
	value string,
	lstat guestServiceNativeLstat,
) (guestServicePathMetadata, bool, error) {
	if ctx == nil || lstat == nil {
		return guestServicePathMetadata{},
			false,
			errGuestServiceExecutablesUnavailable
	}

	if err := ctx.Err(); err != nil {
		return guestServicePathMetadata{}, false, err
	}

	info, err := lstat(value)

	if status := ctx.Err(); status != nil {
		return guestServicePathMetadata{},
			false,
			errors.Join(err, status)
	}

	if err != nil {
		// Native Lstat reports absence directly or through
		// an operating system path error.
		//
		// Do not classify arbitrary wrapped or combined
		// errors as absence.
		if info == nil && os.IsNotExist(err) {
			return guestServicePathMetadata{}, false, nil
		}

		return guestServicePathMetadata{}, false, err
	}

	metadata, err := nativeGuestServicePathMetadata(info)
	if err != nil {
		return guestServicePathMetadata{}, false, err
	}

	return metadata, true, nil
}

// readNativeGuestServiceLink observes a literal link target.
func readNativeGuestServiceLink(
	ctx context.Context,
	value string,
) (string, error) {
	return readNativeGuestServiceLinkWith(
		ctx,
		value,
		os.Readlink,
	)
}

func readNativeGuestServiceLinkWith(
	ctx context.Context,
	value string,
	readlink guestServiceNativeReadlink,
) (string, error) {
	if ctx == nil || readlink == nil {
		return "", errGuestServiceExecutablesUnavailable
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	target, err := readlink(value)

	if status := ctx.Err(); err != nil || status != nil {
		return "", errors.Join(err, status)
	}

	return target, nil
}

// inspectNativeGuestServiceExecutable binds the qualified
// trust traversal to native filesystem observations.
func inspectNativeGuestServiceExecutable(
	ctx context.Context,
	candidate string,
) (bool, error) {
	return inspectGuestServiceExecutableWith(
		ctx,
		candidate,
		guestServicePathOperations{
			lstat:    observeNativeGuestServicePath,
			readlink: readNativeGuestServiceLink,
		},
	)
}

// resolveGuestServiceExecutables resolves the fixed native
// guest service executable configuration.
func resolveGuestServiceExecutables(
	ctx context.Context,
) (guestServiceExecutables, error) {
	return resolveGuestServiceExecutablesWith(
		ctx,
		inspectNativeGuestServiceExecutable,
	)
}
