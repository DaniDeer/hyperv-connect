//go:build windows

package operator

import (
	"os"
	"syscall"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
	"golang.org/x/sys/windows"
)

func newPlatformOutputAttempt(
	file *os.File,
) (nativeLineAttempt, error) {
	raw, err := file.SyscallConn()
	if err != nil {
		return nil, ErrNativeOutputUnavailable
	}

	var validationErr error

	err = raw.Control(func(fd uintptr) {
		validationErr = validateWindowsOutputHandle(
			windows.Handle(fd),
		)
	})

	if err != nil || validationErr != nil {
		return nil, ErrNativeOutputUnavailable
	}

	return func(data []byte) (int, error) {
		return publishWindowsOutput(raw, data)
	}, nil
}

// validateWindowsOutputHandle rejects redirected streams and console
// input handles.
func validateWindowsOutputHandle(
	handle windows.Handle,
) error {
	var mode uint32

	if err := windows.GetConsoleMode(handle, &mode); err != nil {
		return ErrNativeOutputUnavailable
	}

	var info windows.ConsoleScreenBufferInfo

	if err := windows.GetConsoleScreenBufferInfo(
		handle,
		&info,
	); err != nil {
		return ErrNativeOutputUnavailable
	}

	return nil
}

// publishWindowsOutput protects the borrowed handle during one
// synchronous console write.
func publishWindowsOutput(
	raw syscall.RawConn,
	data []byte,
) (int, error) {
	var count int
	var writeErr error

	err := raw.Control(func(fd uintptr) {
		count, writeErr = writeWindowsOutputBytes(
			windows.Handle(fd),
			data,
		)
	})

	if err != nil {
		return 0, ErrNativeOutputUnavailable
	}

	return count, writeErr
}

// writeWindowsOutputBytes writes a bounded ASCII receipt fragment
// through the native Unicode console API.
//
// The operation is synchronous. Its data size is bounded, but a stalled
// console subsystem cannot be forcibly interrupted by this adapter.
// Context and process termination are checked by the owning operation
// immediately before and after the native call.
func writeWindowsOutputBytes(
	handle windows.Handle,
	data []byte,
) (int, error) {
	var buffer [receipt.MaxLineBytes + 1]uint16

	if len(data) == 0 || len(data) > len(buffer) {
		return 0, ErrReceiptOutput
	}

	// The validated fragment cannot exceed the fixed console buffer.
	// Count the prepared code units directly in the Win32 count type.
	var count uint32

	for index, value := range data {
		if value > 0x7f {
			return 0, ErrInvalidReceiptLine
		}

		buffer[index] = uint16(value)
		count++
	}

	var written uint32

	err := windows.WriteConsole(
		handle,
		&buffer[0],
		count,
		&written,
		nil,
	)

	if written > receipt.MaxLineBytes+1 ||
		written > count {
		return 0, ErrReceiptOutput
	}

	if err == nil && written == 0 {
		return 0, ErrReceiptOutput
	}

	return int(written), err
}
