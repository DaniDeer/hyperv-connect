//go:build linux

package operator

import (
	"errors"
	"io"
	"math"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func newPlatformInputAttempt(
	file *os.File,
) (nativeByteAttempt, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, ErrNativeInputUnavailable
	}

	pipe := info.Mode()&os.ModeNamedPipe != 0
	characterDevice := info.Mode()&os.ModeCharDevice != 0

	if !pipe && !characterDevice {
		return nil, ErrNativeInputUnavailable
	}

	raw, err := file.SyscallConn()
	if err != nil {
		return nil, ErrNativeInputUnavailable
	}

	var validationErr error

	err = raw.Control(func(fd uintptr) {
		validationErr = validateLinuxInputDescriptor(fd, pipe)
	})

	if err != nil || validationErr != nil {
		return nil, ErrNativeInputUnavailable
	}

	return func() (byte, bool, error) {
		return observeLinuxInput(raw)
	}, nil
}

// validateLinuxInputDescriptor accepts readable pipes and terminals.
func validateLinuxInputDescriptor(
	fd uintptr,
	pipe bool,
) error {
	if fd > math.MaxInt32 {
		return ErrNativeInputUnavailable
	}

	flags, err := unix.FcntlInt(fd, unix.F_GETFL, 0)
	if err != nil {
		return ErrNativeInputUnavailable
	}

	if flags&unix.O_ACCMODE == unix.O_WRONLY ||
		flags&unix.O_PATH != 0 {
		return ErrNativeInputUnavailable
	}

	if !pipe {
		if _, err := unix.IoctlGetTermios(
			int(fd),
			unix.TCGETS,
		); err != nil {
			return ErrNativeInputUnavailable
		}
	}

	return nil
}

// observeLinuxInput protects the borrowed descriptor against concurrent
// closure during one native observation.
func observeLinuxInput(
	raw syscall.RawConn,
) (byte, bool, error) {
	var value byte
	var available bool
	var observationErr error

	err := raw.Control(func(fd uintptr) {
		value, available, observationErr = readLinuxInputByte(fd)
	})

	if err != nil {
		return 0, false, ErrNativeInputUnavailable
	}

	return value, available, observationErr
}

// readLinuxInputByte performs exactly one nonblocking read attempt.
//
// A previously blocking descriptor is temporarily made nonblocking.
// Its original status flags are restored before the operation returns.
// Exclusive ownership excludes concurrent descriptor flag changes.
func readLinuxInputByte(
	fd uintptr,
) (byte, bool, error) {
	if fd > math.MaxInt32 {
		return 0, false, ErrNativeInputUnavailable
	}

	flags, err := unix.FcntlInt(fd, unix.F_GETFL, 0)
	if err != nil {
		return 0, false, err
	}

	restore := flags&unix.O_NONBLOCK == 0

	if restore {
		if _, err := unix.FcntlInt(
			fd,
			unix.F_SETFL,
			flags|unix.O_NONBLOCK,
		); err != nil {
			return 0, false, err
		}
	}

	var buffer [1]byte

	count, readErr := unix.Read(int(fd), buffer[:])

	if restore {
		if _, err := unix.FcntlInt(
			fd,
			unix.F_SETFL,
			flags,
		); err != nil {
			return 0, false, err
		}
	}

	switch {
	case errors.Is(readErr, unix.EAGAIN):
		return 0, false, nil

	case errors.Is(readErr, unix.EINTR):
		return 0, false, nil

	case readErr != nil:
		return 0, false, readErr

	case count == 0:
		return 0, false, io.EOF

	case count == 1:
		return buffer[0], true, nil

	default:
		return 0, false, ErrReceiptInput
	}
}
