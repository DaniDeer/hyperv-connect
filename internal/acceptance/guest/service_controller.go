package guest

import (
	"context"
	"errors"
	"os"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

var errGuestServiceCommandExecution = errors.New(
	"guest service command execution failed",
)

// guestServiceCommandStreams contains borrowed operator files.
//
// Command execution does not own or close these files.
type guestServiceCommandStreams struct {
	input       *os.File
	output      *os.File
	diagnostics *os.File
}

type guestServiceCommandStart func(
	context.Context,
	process.StreamSpec,
) (guestServiceProcess, error)

// validate checks borrowed files before command acquisition.
//
// Noninteractive commands do not inspect or inherit operator input.
func (streams guestServiceCommandStreams) validate(
	interactive bool,
) error {
	if streams.output == nil ||
		streams.diagnostics == nil ||
		(interactive && streams.input == nil) {
		return errGuestServiceCommandExecution
	}

	if _, err := streams.output.Stat(); err != nil {
		return errors.Join(errGuestServiceCommandExecution, err)
	}

	if _, err := streams.diagnostics.Stat(); err != nil {
		return errors.Join(errGuestServiceCommandExecution, err)
	}

	if interactive {
		if _, err := streams.input.Stat(); err != nil {
			return errors.Join(errGuestServiceCommandExecution, err)
		}
	}

	return nil
}

// runGuestServiceCommandWith composes command construction,
// stream ownership, bounded execution, and typed state capture.
//
// Only a successful state observation returns a nonzero state.
func runGuestServiceCommandWith(
	ctx context.Context,
	operation guestServiceOperation,
	executables guestServiceExecutables,
	streams guestServiceCommandStreams,
	start guestServiceCommandStart,
) (guestServiceState, error) {
	if ctx == nil || start == nil {
		return guestServiceState{}, errGuestServiceCommandExecution
	}

	if err := ctx.Err(); err != nil {
		return guestServiceState{}, errors.Join(
			errGuestServiceCommandExecution,
			err,
		)
	}

	command, err := newGuestServiceCommand(operation, executables)
	if err != nil {
		return guestServiceState{}, errors.Join(
			errGuestServiceCommandExecution,
			err,
		)
	}

	if err := streams.validate(command.interactive); err != nil {
		return guestServiceState{}, err
	}

	spec := process.StreamSpec{
		Executable:       command.executable,
		Arguments:        command.arguments,
		WorkingDirectory: "/",
		Stdout:           streams.output,
		Stderr:           streams.diagnostics,
		WaitDelay:        guestServiceTerminationTimeout,
	}

	if command.interactive {
		spec.Stdin = streams.input
	}

	var capture guestServiceStateCapture

	if operation == guestServiceShow {
		spec.Stdout = &capture
	}

	err = runGuestServiceProcessWith(
		ctx,
		command.timeout,
		func(execution context.Context) (guestServiceProcess, error) {
			return start(execution, spec)
		},
	)
	if err != nil {
		// In particular, do not inspect the capture after failed
		// process cleanup: an unconfirmed process may still write.
		return guestServiceState{}, errors.Join(
			errGuestServiceCommandExecution,
			err,
		)
	}

	if operation != guestServiceShow {
		return guestServiceState{}, nil
	}

	data, err := capture.snapshot()
	if err != nil {
		return guestServiceState{}, errors.Join(
			errGuestServiceCommandExecution,
			err,
		)
	}

	state, err := parseGuestServiceState(data)
	if err != nil {
		return guestServiceState{}, errors.Join(
			errGuestServiceCommandExecution,
			err,
		)
	}

	if err := ctx.Err(); err != nil {
		return guestServiceState{}, errors.Join(
			errGuestServiceCommandExecution,
			err,
		)
	}

	return state, nil
}
