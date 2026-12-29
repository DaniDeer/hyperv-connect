// Package process implements owned subprocess lifecycles
// for native acceptance orchestration.
package process

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var (
	ErrInvalidSpec = errors.New(
		"acceptance process: invalid launch specification",
	)

	ErrStartFailed = errors.New(
		"acceptance process: start failed",
	)

	ErrProcessUnavailable = errors.New(
		"acceptance process: process unavailable",
	)

	ErrWaitFailed = errors.New(
		"acceptance process: exit observation failed",
	)

	ErrTerminationFailed = errors.New(
		"acceptance process: termination failed",
	)
)

// Spec describes direct executable invocation.
// The output file is borrowed, not owned by the process component.
type Spec struct {
	Executable       string
	Arguments        []string
	WorkingDirectory string
	Output           *os.File
}

// ExitResult contains the independently observed process exit.
type ExitResult struct {
	Code       int
	Successful bool
}

// Process owns a successfully acquired subprocess.
//
// The exit result is published by closing done after the
// single command wait operation has completed.
type Process struct {
	process *os.Process
	done    chan struct{}
	result  ExitResult
	waitErr error
}

// validLaunchSpec validates the common direct invocation contract.
func validLaunchSpec(
	executable string,
	workingDirectory string,
	arguments []string,
) bool {
	if !filepath.IsAbs(executable) ||
		filepath.Clean(executable) != executable ||
		strings.ContainsRune(executable, '\x00') ||
		!filepath.IsAbs(workingDirectory) ||
		filepath.Clean(workingDirectory) != workingDirectory ||
		strings.ContainsRune(workingDirectory, '\x00') {
		return false
	}

	for _, argument := range arguments {
		if strings.ContainsRune(argument, '\x00') {
			return false
		}
	}

	return true
}

// newCommand constructs a direct executable invocation.
func newCommand(
	executable string,
	workingDirectory string,
	arguments []string,
) *exec.Cmd {
	// The orchestration layer supplies the executable and arguments.
	// No command shell or command-string interpretation is used.
	command := exec.Command(executable, arguments...) // #nosec G204 -- Explicit executable path and argument vector.

	command.Dir = workingDirectory

	return command
}

// Start starts a process without an intermediary command shell.
func Start(spec Spec) (*Process, error) {
	if !validLaunchSpec(
		spec.Executable,
		spec.WorkingDirectory,
		spec.Arguments,
	) || spec.Output == nil {
		return nil, ErrInvalidSpec
	}

	if _, err := spec.Output.Stat(); err != nil {
		return nil, ErrInvalidSpec
	}

	command := newCommand(
		spec.Executable,
		spec.WorkingDirectory,
		spec.Arguments,
	)

	command.Stdout = spec.Output
	command.Stderr = spec.Output

	return startCommand(command)
}

// startCommand transfers ownership only after process acquisition
// succeeds. Both launch APIs use the same exit observer.
func startCommand(command *exec.Cmd) (*Process, error) {
	configureProcess(command)

	if err := command.Start(); err != nil {
		return nil, ErrStartFailed
	}

	owned := &Process{
		process: command.Process,
		done:    make(chan struct{}),
	}

	go owned.observeExit(command)

	return owned, nil
}

// observeExit is the exclusive owner of the command wait
// operation and publication of its terminal result.
func (p *Process) observeExit(command *exec.Cmd) {
	defer close(p.done)

	err := command.Wait()

	if command.ProcessState == nil {
		p.waitErr = ErrWaitFailed
		return
	}

	if err != nil {
		var exitError *exec.ExitError

		if !errors.As(err, &exitError) {
			p.waitErr = ErrWaitFailed
			return
		}
	}

	p.result = ExitResult{
		Code:       command.ProcessState.ExitCode(),
		Successful: command.ProcessState.Success(),
	}
}

// PID returns the acquired process identifier.
func (p *Process) PID() int {
	if p == nil || p.process == nil {
		return 0
	}

	return p.process.Pid
}

// Done is closed when process exit observation has completed.
func (p *Process) Done() <-chan struct{} {
	if p == nil {
		return nil
	}

	return p.done
}

// Wait observes process exit without implicitly terminating
// the process when the waiting context is cancelled.
//
// An unsuccessful exit is a valid observation, not a wait error.
func (p *Process) Wait(ctx context.Context) (ExitResult, error) {
	if p == nil || p.done == nil {
		return ExitResult{}, ErrProcessUnavailable
	}

	if ctx == nil {
		return ExitResult{}, ErrWaitFailed
	}

	// Prefer an already published exit result.
	select {
	case <-p.done:
		return p.result, p.waitErr
	default:
	}

	select {
	case <-p.done:
		return p.result, p.waitErr

	case <-ctx.Done():
		// Prefer a completed observation when cancellation
		// and process completion occur concurrently.
		select {
		case <-p.done:
			return p.result, p.waitErr
		default:
			return ExitResult{}, ctx.Err()
		}
	}
}

// Kill requests immediate termination of the owned process.
// Successful termination requests still require exit observation.
func (p *Process) Kill() error {
	if p == nil || p.process == nil || p.done == nil {
		return ErrProcessUnavailable
	}

	select {
	case <-p.done:
		return nil
	default:
	}

	if err := p.process.Kill(); err != nil &&
		!errors.Is(err, os.ErrProcessDone) {
		return ErrTerminationFailed
	}

	return nil
}
