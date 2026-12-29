package process

import (
	"io"
	"os"
	"reflect"
	"time"
)

// StreamSpec describes direct executable invocation with
// independently supplied input and output streams.
//
// All streams are borrowed. The caller retains ownership.
//
// A nil Stdin disables standard input. Output writers must
// remain available until exit observation has completed.
//
// Non-file output writers must provide bounded, nonblocking
// write operations. WaitDelay bounds inherited output pipes,
// not arbitrary blocking writer implementations.
//
// Distinct output writers may be used concurrently.
type StreamSpec struct {
	Executable       string
	Arguments        []string
	WorkingDirectory string
	Stdin            *os.File
	Stdout           io.Writer
	Stderr           io.Writer
	WaitDelay        time.Duration
}

// validStreamWriter rejects missing and typed-nil writers,
// including unavailable borrowed file handles.
func validStreamWriter(writer io.Writer) bool {
	if writer == nil {
		return false
	}

	value := reflect.ValueOf(writer)

	switch value.Kind() {
	case reflect.Chan,
		reflect.Func,
		reflect.Interface,
		reflect.Map,
		reflect.Pointer,
		reflect.Slice:
		if value.IsNil() {
			return false
		}
	}

	if file, ok := writer.(*os.File); ok {
		_, err := file.Stat()
		return err == nil
	}

	return true
}

// StartWithStreams starts an owned process without using
// an intermediary command shell.
//
// Process termination and exit observation retain the
// existing Process ownership contract.
func StartWithStreams(spec StreamSpec) (*Process, error) {
	if !validLaunchSpec(
		spec.Executable,
		spec.WorkingDirectory,
		spec.Arguments,
	) ||
		spec.WaitDelay <= 0 ||
		!validStreamWriter(spec.Stdout) ||
		!validStreamWriter(spec.Stderr) {
		return nil, ErrInvalidSpec
	}

	if spec.Stdin != nil {
		if _, err := spec.Stdin.Stat(); err != nil {
			return nil, ErrInvalidSpec
		}
	}

	command := newCommand(
		spec.Executable,
		spec.WorkingDirectory,
		spec.Arguments,
	)

	// Keep the command's input interface nil when input
	// is disabled, rather than assigning a typed-nil file.
	if spec.Stdin != nil {
		command.Stdin = spec.Stdin
	}

	command.Stdout = spec.Stdout
	command.Stderr = spec.Stderr
	command.WaitDelay = spec.WaitDelay

	return startCommand(command)
}
