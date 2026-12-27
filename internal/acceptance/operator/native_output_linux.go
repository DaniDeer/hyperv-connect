//go:build linux

package operator

import (
	"errors"
	"math"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func newPlatformOutputAttempt(
	file *os.File,
) (nativeLineAttempt, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, ErrNativeOutputUnavailable
	}

	pipe := info.Mode()&os.ModeNamedPipe != 0
	characterDevice := info.Mode()&os.ModeCharDevice != 0

	if !pipe && !characterDevice {
		return nil, ErrNativeOutputUnavailable
	}

	raw, err := file.SyscallConn()
	if err != nil {
		return nil, ErrNativeOutputUnavailable
	}

	var validationErr error

	err = raw.Control(func(fd uintptr) {
		validationErr = validateLinuxOutputDescriptor(fd, pipe)
	})

	if err != nil || validationErr != nil {
		return nil, ErrNativeOutputUnavailable
	}

	return func(data []byte) (int, error) {
		return publishLinuxOutput(raw, data)
	}, nil
}

// validateLinuxOutputDescriptor accepts writable pipes and terminals.
func validateLinuxOutputDescriptor(
	fd uintptr,
	pipe bool,
) error {
	if fd > math.MaxInt32 {
		return ErrNativeOutputUnavailable
	}

	flags, err := unix.FcntlInt(fd, unix.F_GETFL, 0)
	if err != nil {
		return ErrNativeOutputUnavailable
	}

	if flags&unix.O_ACCMODE == unix.O_RDONLY ||
		flags&unix.O_PATH != 0 {
		return ErrNativeOutputUnavailable
	}

	if !pipe {
		if _, err := unix.IoctlGetTermios(
			int(fd),
			unix.TCGETS,
		); err != nil {
			return ErrNativeOutputUnavailable
		}
	}

	return nil
}

// publishLinuxOutput protects the borrowed descriptor during one
// native write attempt.
func publishLinuxOutput(
	raw syscall.RawConn,
	data []byte,
) (int, error) {
	var count int
	var writeErr error

	err := raw.Control(func(fd uintptr) {
		count, writeErr = writeLinuxOutputBytes(fd, data)
	})

	if err != nil {
		return 0, ErrNativeOutputUnavailable
	}

	return count, writeErr
}

// writeLinuxOutputBytes performs one nonblocking write attempt.
//
// A previously blocking descriptor is temporarily made nonblocking.
// Its original status flags are restored before the operation returns.
// Exclusive ownership excludes concurrent descriptor flag changes.
func writeLinuxOutputBytes(
	fd uintptr,
	data []byte,
) (int, error) {
	if fd > math.MaxInt32 {
		return 0, ErrNativeOutputUnavailable
	}

	flags, err := unix.FcntlInt(fd, unix.F_GETFL, 0)
	if err != nil {
		return 0, err
	}

	restore := flags&unix.O_NONBLOCK == 0

	if restore {
		if _, err := unix.FcntlInt(
			fd,
			unix.F_SETFL,
			flags|unix.O_NONBLOCK,
		); err != nil {
			return 0, err
		}
	}

	count, writeErr := unix.Write(int(fd), data)

	if count < 0 {
		count = 0
	}

	if restore {
		if _, err := unix.FcntlInt(
			fd,
			unix.F_SETFL,
			flags,
		); err != nil {
			return count, err
		}
	}

	if errors.Is(writeErr, unix.EAGAIN) ||
		errors.Is(writeErr, unix.EINTR) {
		return count, nil
	}

	return count, writeErr
}
