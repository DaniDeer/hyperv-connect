package guest

import (
	"context"
	"errors"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

var (
	errGuestServiceProcessFailed = errors.New(
		"guest service process failed",
	)

	errGuestServiceProcessCleanupFailed = errors.New(
		"guest service process cleanup failed",
	)
)

// guestServiceProcess represents an independently owned
// native service command process.
//
// A successful Wait establishes completed process exit.
// Kill requests termination and must be followed by Wait.
type guestServiceProcess interface {
	Wait(context.Context) (process.ExitResult, error)
	Kill() error
}

// guestServiceProcessStart acquires a service command process.
//
// The adapter must return a nil interface when no process
// was acquired. Any returned process transfers ownership,
// including an inconsistent acquisition with an error.
type guestServiceProcessStart func(
	context.Context,
) (guestServiceProcess, error)

// cleanupGuestServiceProcess requests termination and
// independently observes the exit of an acquired process.
//
// The cleanup context preserves caller values but receives
// its own cancellation and deadline.
func cleanupGuestServiceProcess(
	ctx context.Context,
	owned guestServiceProcess,
) error {
	cleanup, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		guestServiceTerminationTimeout,
	)
	defer cancel()

	killErr := owned.Kill()

	// Exit observation remains necessary even if requesting
	// termination failed.
	_, waitErr := owned.Wait(cleanup)

	status := cleanup.Err()

	if killErr != nil || waitErr != nil || status != nil {
		return errors.Join(
			errGuestServiceProcessCleanupFailed,
			killErr,
			waitErr,
			status,
		)
	}

	return nil
}

// runGuestServiceProcessWith executes one bounded process
// lifecycle.
//
// Cancellation and failed exit observation require bounded
// cleanup independently of the cancelled execution context.
func runGuestServiceProcessWith(
	ctx context.Context,
	timeout time.Duration,
	start guestServiceProcessStart,
) error {
	if ctx == nil ||
		start == nil ||
		timeout <= 0 ||
		timeout > guestServiceAuthorizationTimeout {
		return errGuestServiceProcessFailed
	}

	bounded, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if err := bounded.Err(); err != nil {
		return errors.Join(errGuestServiceProcessFailed, err)
	}

	owned, err := start(bounded)

	status := bounded.Err()

	if err != nil || status != nil || owned == nil {
		var cleanupErr error

		if owned != nil {
			cleanupErr = cleanupGuestServiceProcess(ctx, owned)
		}

		return errors.Join(
			errGuestServiceProcessFailed,
			err,
			status,
			cleanupErr,
		)
	}

	result, err := owned.Wait(bounded)

	status = bounded.Err()

	if err != nil {
		return errors.Join(
			errGuestServiceProcessFailed,
			err,
			status,
			cleanupGuestServiceProcess(ctx, owned),
		)
	}

	// Exit has already been independently observed. No
	// additional termination request is necessary.
	if status != nil {
		return errors.Join(errGuestServiceProcessFailed, status)
	}

	if !result.Successful || result.Code != 0 {
		return errGuestServiceProcessFailed
	}

	return nil
}
