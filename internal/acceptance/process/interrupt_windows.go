package process

import (
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const maxConsoleProcessCount = 4096

// configureProcess prepares an isolated Windows process group
// without detaching the child from the current console.
func configureProcess(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
	}
}

func requestProcessInterrupt(owned *os.Process) error {
	if owned.Pid <= 0 ||
		uint64(owned.Pid) > uint64(^uint32(0)) {
		return ErrProcessUnavailable
	}

	groupID := uint32(owned.Pid)

	var interruptErr error

	err := owned.WithHandle(func(handle uintptr) {
		interruptErr = requestWindowsGroupInterrupt(
			windows.Handle(handle),
			groupID,
		)
	})
	if err != nil {
		return ErrProcessUnavailable
	}

	return interruptErr
}

// requestWindowsGroupInterrupt requires the caller to retain a valid
// handle to the process group leader throughout the operation.
func requestWindowsGroupInterrupt(
	handle windows.Handle,
	groupID uint32,
) error {
	if handle == 0 || groupID == 0 {
		return ErrProcessUnavailable
	}

	event, err := windows.WaitForSingleObject(handle, 0)
	if err != nil {
		return ErrInterruptFailed
	}

	if event == windows.WAIT_OBJECT_0 {
		return ErrProcessUnavailable
	}

	if event != uint32(windows.WAIT_TIMEOUT) {
		return ErrInterruptFailed
	}

	if !consoleContainsProcess(groupID) {
		return ErrInterruptFailed
	}

	// Recheck process liveness immediately before dispatch.
	event, err = windows.WaitForSingleObject(handle, 0)
	if err != nil {
		return ErrInterruptFailed
	}

	if event == windows.WAIT_OBJECT_0 {
		return ErrProcessUnavailable
	}

	if event != uint32(windows.WAIT_TIMEOUT) {
		return ErrInterruptFailed
	}

	if err := windows.GenerateConsoleCtrlEvent(
		windows.CTRL_BREAK_EVENT,
		groupID,
	); err != nil {
		return ErrInterruptFailed
	}

	return nil
}

// consoleContainsProcess checks membership of the current console.
// An unavailable or oversized process list fails closed.
func consoleContainsProcess(processID uint32) bool {
	if processID == 0 {
		return false
	}

	procedure := windows.NewLazySystemDLL(
		"kernel32.dll",
	).NewProc("GetConsoleProcessList")

	if err := procedure.Find(); err != nil {
		return false
	}

	var identifiers [maxConsoleProcessCount]uint32

	// #nosec G103 -- Fixed-size writable Win32 process identifier buffer.
	count, _, _ := procedure.Call(
		uintptr(unsafe.Pointer(&identifiers[0])),
		uintptr(len(identifiers)),
	)
	runtime.KeepAlive(&identifiers)

	if count == 0 || count > uintptr(len(identifiers)) {
		return false
	}

	for _, identifier := range identifiers[:int(count)] {
		if identifier == processID {
			return true
		}
	}

	return false
}
