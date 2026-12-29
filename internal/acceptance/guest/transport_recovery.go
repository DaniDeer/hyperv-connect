package guest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

const (
	guestTransportRecoveryInitialTimeout      = 2 * time.Second
	guestTransportRecoveryInterruptionTimeout = 120 * time.Second
	guestTransportRecoveryRestorationTimeout  = 120 * time.Second
)

var (
	errInvalidGuestTransportRecovery = errors.New(
		"invalid guest transport recovery",
	)
	errGuestTransportRecovery = errors.New(
		"guest transport recovery failed",
	)
)

type guestTransportRecoveryOperations struct {
	authorize        func(context.Context) error
	verifyInitial    func(context.Context) error
	stopService      func(context.Context) error
	awaitInterrupted func(context.Context) error
	releaseHold      func(context.Context) error
	startService     func(context.Context) error
	awaitRecovered   func(context.Context) error
	now              func() time.Time
}

type guestTransportRecoveryResult struct {
	elapsed time.Duration
}

func (operations guestTransportRecoveryOperations) valid(
	mode profile.Mode,
) bool {
	return (mode == profile.ModeStandard ||
		mode == profile.ModeCapacity) &&
		operations.authorize != nil &&
		operations.verifyInitial != nil &&
		operations.stopService != nil &&
		operations.awaitInterrupted != nil &&
		operations.startService != nil &&
		operations.awaitRecovered != nil &&
		operations.now != nil &&
		(mode != profile.ModeCapacity ||
			operations.releaseHold != nil)
}

// guestTransportRecoveryContextError also rejects observations that
// arrive after a deadline but before cancellation has been delivered.
func guestTransportRecoveryContextError(
	ctx context.Context,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if deadline, ok := ctx.Deadline(); ok &&
		time.Until(deadline) <= 0 {
		return context.DeadlineExceeded
	}

	return nil
}

// guestTransportRecoveryStatus preserves both an operation failure and
// concurrent cancellation, together with the failed recovery stage.
func guestTransportRecoveryStatus(
	ctx context.Context,
	stage string,
	cause error,
) error {
	failure := errors.Join(
		cause,
		guestTransportRecoveryContextError(ctx),
	)

	if failure == nil {
		return nil
	}

	return errors.Join(
		errGuestTransportRecovery,
		fmt.Errorf("%s: %w", stage, failure),
	)
}

func runGuestTransportRecoveryStep(
	ctx context.Context,
	stage string,
	operation func(context.Context) error,
) error {
	if err := guestTransportRecoveryStatus(
		ctx,
		stage,
		nil,
	); err != nil {
		return err
	}

	return guestTransportRecoveryStatus(
		ctx,
		stage,
		operation(ctx),
	)
}

func runGuestTransportRecoveryBoundedStep(
	ctx context.Context,
	stage string,
	timeout time.Duration,
	operation func(context.Context) error,
) error {
	execution, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	return runGuestTransportRecoveryStep(
		execution,
		stage,
		operation,
	)
}

// restoreGuestTransport uses one restoration context for both service
// acquisition and gateway observation. Its deadline is never reset
// between the two operations.
func restoreGuestTransport(
	ctx context.Context,
	operations guestTransportRecoveryOperations,
) (guestTransportRecoveryResult, error) {
	execution, cancel := context.WithTimeout(
		ctx,
		guestTransportRecoveryRestorationTimeout,
	)
	defer cancel()

	if err := guestTransportRecoveryStatus(
		execution,
		"recovery measurement",
		nil,
	); err != nil {
		return guestTransportRecoveryResult{}, err
	}

	started := operations.now()

	if err := runGuestTransportRecoveryStep(
		execution,
		"service restart",
		operations.startService,
	); err != nil {
		return guestTransportRecoveryResult{}, err
	}

	if err := runGuestTransportRecoveryStep(
		execution,
		"gateway restoration",
		operations.awaitRecovered,
	); err != nil {
		return guestTransportRecoveryResult{}, err
	}

	finished := operations.now()

	var measurementErr error

	if finished.Before(started) {
		measurementErr = errors.New(
			"recovery clock moved backwards",
		)
	}

	if err := guestTransportRecoveryStatus(
		execution,
		"recovery measurement",
		measurementErr,
	); err != nil {
		return guestTransportRecoveryResult{}, err
	}

	return guestTransportRecoveryResult{
		elapsed: finished.Sub(started),
	}, nil
}

// runGuestTransportRecoveryWith coordinates managed transport recovery.
//
// A successful recovery requires initial connectivity, service stop,
// observed transport interruption, acknowledged held-flow release in
// capacity mode, service restart, and observed gateway restoration.
//
// The caller retains ownership of the service and held resources,
// including responsibility for cleanup after any failure.
func runGuestTransportRecoveryWith(
	ctx context.Context,
	mode profile.Mode,
	operations guestTransportRecoveryOperations,
) (guestTransportRecoveryResult, error) {
	if ctx == nil || !operations.valid(mode) {
		return guestTransportRecoveryResult{},
			errInvalidGuestTransportRecovery
	}

	if err := runGuestTransportRecoveryStep(
		ctx,
		"authorization",
		operations.authorize,
	); err != nil {
		return guestTransportRecoveryResult{}, err
	}

	if err := runGuestTransportRecoveryBoundedStep(
		ctx,
		"initial gateway connectivity",
		guestTransportRecoveryInitialTimeout,
		operations.verifyInitial,
	); err != nil {
		return guestTransportRecoveryResult{}, err
	}

	if err := runGuestTransportRecoveryStep(
		ctx,
		"service stop",
		operations.stopService,
	); err != nil {
		return guestTransportRecoveryResult{}, err
	}

	if err := runGuestTransportRecoveryBoundedStep(
		ctx,
		"transport interruption",
		guestTransportRecoveryInterruptionTimeout,
		operations.awaitInterrupted,
	); err != nil {
		return guestTransportRecoveryResult{}, err
	}

	if mode == profile.ModeCapacity {
		if err := runGuestTransportRecoveryStep(
			ctx,
			"held-flow release",
			operations.releaseHold,
		); err != nil {
			return guestTransportRecoveryResult{}, err
		}
	}

	return restoreGuestTransport(ctx, operations)
}
