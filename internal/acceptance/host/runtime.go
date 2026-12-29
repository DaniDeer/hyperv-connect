package host

import (
	"context"
	"errors"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var errHostRuntimeUnavailable = errors.New(
	"host runtime: orchestration unavailable",
)

// hostRuntimeOperations binds the readiness and shutdown
// operations of one acquired host process.
//
// Cleanup ownership transfers to shutdown when it is invoked.
// Before that transfer, cleanup belongs to runtime orchestration.
type hostRuntimeOperations struct {
	done                       <-chan struct{}
	waitForListener            func(context.Context) error
	announceGuest              func(context.Context) error
	waitForInitialConnectivity func(context.Context, bool) error
	waitForCapacityBaseline    func(context.Context) (hostCapacityBaseline, error)
	waitForCapacitySaturation  func(context.Context, hostCapacityBaseline) error
	waitForRecovery            func(context.Context, bool, hostCapacityBaseline) error
	shutdown                   func(context.Context, string, hostShutdownFinalVerifier) error
	publishOfflineContext      func(context.Context, profile.Mode, hostCapacityBaseline) error
	cleanup                    func() error
}

func (o hostRuntimeOperations) valid(mode profile.Mode) bool {
	if o.done == nil ||
		o.waitForListener == nil ||
		o.announceGuest == nil ||
		o.waitForInitialConnectivity == nil ||
		o.waitForRecovery == nil ||
		o.shutdown == nil ||
		o.cleanup == nil {
		return false
	}

	switch mode {
	case profile.ModeStandard:
		return true

	case profile.ModeCapacity:
		return o.waitForCapacityBaseline != nil &&
			o.waitForCapacitySaturation != nil

	default:
		return false
	}
}

// hostRuntimeStatus rejects cancellation and premature process exit
// before ownership can transfer to controlled shutdown.
func hostRuntimeStatus(
	ctx context.Context,
	done <-chan struct{},
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	select {
	case <-done:
		return errHostTerminationProcessExited
	default:
		return nil
	}
}

// runHostRuntimeStep checks process ownership and cancellation
// both before and after a readiness or operator operation.
func runHostRuntimeStep(
	ctx context.Context,
	done <-chan struct{},
	operation func(context.Context) error,
) error {
	if err := hostRuntimeStatus(ctx, done); err != nil {
		return err
	}

	err := operation(ctx)

	return errors.Join(err, hostRuntimeStatus(ctx, done))
}

// runHostRuntime qualifies all live phases of one acquired process.
//
// Before shutdown invocation, this function owns failure cleanup.
// The shutdown operation takes that responsibility upon invocation,
// including when its own construction or execution fails.
func runHostRuntime(
	ctx context.Context,
	mode profile.Mode,
	runID string,
	operations hostRuntimeOperations,
) (resultErr error) {
	if operations.cleanup == nil {
		return errHostRuntimeUnavailable
	}

	transferred := false

	defer func() {
		if !transferred {
			resultErr = errors.Join(resultErr, operations.cleanup())
		}
	}()

	if ctx == nil || !operations.valid(mode) {
		return errHostRuntimeUnavailable
	}

	if _, err := receipt.Encode(receipt.Receipt{
		Kind:  receipt.ShutdownAuthorized,
		RunID: runID,
	}); err != nil {
		return err
	}

	if err := runHostRuntimeStep(
		ctx,
		operations.done,
		operations.waitForListener,
	); err != nil {
		return err
	}

	if err := runHostRuntimeStep(
		ctx,
		operations.done,
		operations.announceGuest,
	); err != nil {
		return err
	}

	requireCapacity := mode == profile.ModeCapacity

	if err := runHostRuntimeStep(
		ctx,
		operations.done,
		func(stepContext context.Context) error {
			return operations.waitForInitialConnectivity(
				stepContext,
				requireCapacity,
			)
		},
	); err != nil {
		return err
	}

	var baseline hostCapacityBaseline

	if requireCapacity {
		if err := hostRuntimeStatus(ctx, operations.done); err != nil {
			return err
		}

		observed, err := operations.waitForCapacityBaseline(ctx)
		if err := errors.Join(
			err,
			hostRuntimeStatus(ctx, operations.done),
		); err != nil {
			return err
		}

		if !observed.valid(observed.timestamp) {
			return errInvalidHostCapacityEvidence
		}

		baseline = observed

		if err := runHostRuntimeStep(
			ctx,
			operations.done,
			func(stepContext context.Context) error {
				return operations.waitForCapacitySaturation(
					stepContext,
					baseline,
				)
			},
		); err != nil {
			return err
		}
	}

	if err := runHostRuntimeStep(
		ctx,
		operations.done,
		func(stepContext context.Context) error {
			return operations.waitForRecovery(
				stepContext,
				requireCapacity,
				baseline,
			)
		},
	); err != nil {
		return err
	}

	verify, err := newHostShutdownModeVerifier(mode, baseline)
	if err != nil {
		return err
	}

	if err := hostRuntimeStatus(ctx, operations.done); err != nil {
		return err
	}

	transferred = true

	if err := operations.shutdown(ctx, runID, verify); err != nil {
		return err
	}

	if operations.publishOfflineContext == nil {
		return nil
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	err = operations.publishOfflineContext(ctx, mode, baseline)

	return errors.Join(err, ctx.Err())
}
