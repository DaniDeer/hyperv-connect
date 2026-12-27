//go:build windows

package operator

import (
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const consoleKeyEvent = 0x0001

var (
	consoleKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	consoleInputEventCount = consoleKernel32.NewProc(
		"GetNumberOfConsoleInputEvents",
	)

	consoleReadInput = consoleKernel32.NewProc(
		"ReadConsoleInputW",
	)
)

// consoleInputRecord matches the Windows INPUT_RECORD layout using
// the KEY_EVENT_RECORD member of its event union.
type consoleInputRecord struct {
	eventType uint16
	_         uint16
	keyDown   uint32
	repeat    uint16
	_         uint16
	_         uint16
	character uint16
	_         uint32
}

func newPlatformInputAttempt(
	file *os.File,
) (nativeByteAttempt, error) {
	if err := consoleInputEventCount.Find(); err != nil {
		return nil, ErrNativeInputUnavailable
	}

	if err := consoleReadInput.Find(); err != nil {
		return nil, ErrNativeInputUnavailable
	}

	raw, err := file.SyscallConn()
	if err != nil {
		return nil, ErrNativeInputUnavailable
	}

	var validationErr error

	err = raw.Control(func(fd uintptr) {
		validationErr = validateWindowsInputHandle(
			windows.Handle(fd),
		)
	})

	if err != nil || validationErr != nil {
		return nil, ErrNativeInputUnavailable
	}

	var pending consoleKeyBuffer

	return func() (byte, bool, error) {
		if value, available := pending.next(); available {
			return value, true, nil
		}

		return observeWindowsInput(raw, &pending)
	}, nil
}

// validateWindowsInputHandle rejects redirected streams and console
// output handles.
func validateWindowsInputHandle(
	handle windows.Handle,
) error {
	var mode uint32

	if err := windows.GetConsoleMode(handle, &mode); err != nil {
		return ErrNativeInputUnavailable
	}

	_, err := pendingConsoleEvents(handle)

	return err
}

func pendingConsoleEvents(
	handle windows.Handle,
) (uint32, error) {
	var count uint32

	// #nosec G103 -- Writable DWORD output for the synchronous Win32 API.
	success, _, _ := consoleInputEventCount.Call(
		uintptr(handle),
		uintptr(unsafe.Pointer(&count)),
	)
	runtime.KeepAlive(&count)

	if success == 0 {
		return 0, ErrReceiptInput
	}

	return count, nil
}

// observeWindowsInput protects the borrowed handle during one native
// console observation.
func observeWindowsInput(
	raw syscall.RawConn,
	pending *consoleKeyBuffer,
) (byte, bool, error) {
	var value byte
	var available bool
	var observationErr error

	err := raw.Control(func(fd uintptr) {
		value, available, observationErr = readWindowsInputEvent(
			windows.Handle(fd),
			pending,
		)
	})

	if err != nil {
		return 0, false, ErrNativeInputUnavailable
	}

	return value, available, observationErr
}

// readWindowsInputEvent consumes at most one available console event.
//
// The console input queue must have exactly one reader, and no competing
// consumer may remove or flush events between observation and acquisition.
func readWindowsInputEvent(
	handle windows.Handle,
	pending *consoleKeyBuffer,
) (byte, bool, error) {
	count, err := pendingConsoleEvents(handle)
	if err != nil {
		return 0, false, err
	}

	if count == 0 {
		return 0, false, nil
	}

	var record consoleInputRecord
	var read uint32

	// #nosec G103 -- One ABI-compatible INPUT_RECORD and writable DWORD.
	success, _, _ := consoleReadInput.Call(
		uintptr(handle),
		uintptr(unsafe.Pointer(&record)),
		1,
		uintptr(unsafe.Pointer(&read)),
	)
	runtime.KeepAlive(&record)
	runtime.KeepAlive(&read)

	if success == 0 || read != 1 {
		return 0, false, ErrReceiptInput
	}

	if record.eventType != consoleKeyEvent {
		return 0, false, nil
	}

	pending.accept(
		record.keyDown != 0,
		record.repeat,
		record.character,
	)

	value, available := pending.next()

	return value, available, nil
}
