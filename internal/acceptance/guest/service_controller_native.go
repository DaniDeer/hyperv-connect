package guest

import (
	"context"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

// startNativeGuestServiceCommand acquires a directly invoked process.
//
// Ownership transfers to the bounded execution layer only after
// successful acquisition. The execution layer remains responsible
// for exit observation and cancellation cleanup.
func startNativeGuestServiceCommand(
	ctx context.Context,
	spec process.StreamSpec,
) (guestServiceProcess, error) {
	if ctx == nil {
		return nil, errGuestServiceCommandExecution
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	owned, err := process.StartWithStreams(spec)

	// Normalize failed acquisition to a genuinely nil interface,
	// rather than returning an interface containing a nil pointer.
	if owned == nil {
		return nil, err
	}

	// Once acquired, retain ownership information even if an error
	// accompanies the process. The execution layer performs cleanup.
	return owned, err
}

// runGuestServiceCommand connects the qualified command controller
// to native process acquisition.
//
// Executable paths must have been supplied by the qualified service
// executable resolution layer.
func runGuestServiceCommand(
	ctx context.Context,
	operation guestServiceOperation,
	executables guestServiceExecutables,
	streams guestServiceCommandStreams,
) (guestServiceState, error) {
	return runGuestServiceCommandWith(
		ctx,
		operation,
		executables,
		streams,
		startNativeGuestServiceCommand,
	)
}
