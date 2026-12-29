package guest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var (
	errInvalidGuestHandler = errors.New(
		"invalid guest acceptance handler",
	)

	errGuestHandler = errors.New(
		"guest acceptance failed",
	)
)

// guestHandlerCompletion prepares the final local acceptance evidence
// before the shutdown coordinator publishes its completion receipt.
type guestHandlerCompletion func(
	context.Context,
	receipt.Receipt,
) error

// guestHandlerOperations composes the independently qualified guest
// components without introducing additional resource ownership.
type guestHandlerOperations struct {
	prepare func(
		context.Context,
		profile.Mode,
		profile.GuestProfile,
		guestNativePreflightStreams,
	) (guestNativePreflight, error)

	initial func(
		context.Context,
		guestPreflight,
	) (receipt.Counters, error)

	openRecovery func(
		context.Context,
		networkprobe.ExternalProbeSettings,
	) (*guestRecoveryHold, error)

	observeCapacity func(
		context.Context,
		*guestRecoveryHold,
	) error

	recoverTransport func(
		context.Context,
		guestPreflight,
		*guestRecoveryHold,
	) (guestTransportRecoveryResult, error)

	recovered func(
		context.Context,
		guestPreflight,
	) (receipt.Counters, error)

	publish func(
		context.Context,
		string,
		guestEvidence,
	) error

	shutdown func(
		context.Context,
		guestNativePreflight,
		guestHandlerCompletion,
	) (guestShutdownResult, error)

	closeRecovery func(
		context.Context,
		*guestRecoveryHold,
	) error

	closeShutdown func(
		context.Context,
		*guestShutdownHold,
	) error

	closeService func(
		context.Context,
		*guestServiceLifecycle,
	) error
}

// guestHandlerCleanupTimeout bounds each independent final cleanup
// operation without extending any acceptance phase.
const guestHandlerCleanupTimeout = 10 * time.Second

func (operations guestHandlerOperations) valid() bool {
	return operations.prepare != nil &&
		operations.initial != nil &&
		operations.openRecovery != nil &&
		operations.observeCapacity != nil &&
		operations.recoverTransport != nil &&
		operations.recovered != nil &&
		operations.publish != nil &&
		operations.shutdown != nil &&
		operations.closeRecovery != nil &&
		operations.closeShutdown != nil &&
		operations.closeService != nil
}

// guestHandlerExecution retains the ownership transferred by each
// completed or partially completed acquisition operation.
type guestHandlerExecution struct {
	operations          guestHandlerOperations
	prepared            guestNativePreflight
	service             *guestServiceLifecycle
	recoveryHold        *guestRecoveryHold
	shutdownHold        *guestShutdownHold
	completion          receipt.Receipt
	completionAttempted bool
	completionErr       error
}

func guestHandlerStatus(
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
		errGuestHandler,
		fmt.Errorf("%s: %w", stage, failure),
	)
}

// closeGuestHandlerResource retains ownership on failure so that final
// cleanup may retry an unsuccessful earlier release.
func closeGuestHandlerResource[T any](
	ctx context.Context,
	stage string,
	resource **T,
	closeResource func(context.Context, *T) error,
) error {
	if *resource == nil {
		return nil
	}

	cleanup, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		guestHandlerCleanupTimeout,
	)
	defer cancel()

	err := closeResource(cleanup, *resource)

	if status := guestHandlerStatus(
		cleanup,
		stage,
		err,
	); status != nil {
		return status
	}

	*resource = nil

	return nil
}

// cleanup releases flow ownership before managed service ownership.
//
// Every cleanup operation has an independent deadline. A failed
// release does not suppress the remaining cleanup operations or
// replace the original acceptance failure.
func (execution *guestHandlerExecution) cleanup(
	ctx context.Context,
) error {
	recoveryErr := closeGuestHandlerResource(
		ctx,
		"recovery hold cleanup",
		&execution.recoveryHold,
		execution.operations.closeRecovery,
	)

	shutdownErr := closeGuestHandlerResource(
		ctx,
		"shutdown hold cleanup",
		&execution.shutdownHold,
		execution.operations.closeShutdown,
	)

	serviceErr := closeGuestHandlerResource(
		ctx,
		"managed service cleanup",
		&execution.service,
		execution.operations.closeService,
	)

	return errors.Join(
		recoveryErr,
		shutdownErr,
		serviceErr,
	)
}

func (execution *guestHandlerExecution) publish(
	ctx context.Context,
	value guestEvidence,
) error {
	if err := guestHandlerStatus(
		ctx,
		"evidence publication",
		nil,
	); err != nil {
		return err
	}

	err := execution.operations.publish(
		ctx,
		execution.prepared.prepared.reportDirectory,
		value,
	)

	return guestHandlerStatus(
		ctx,
		"evidence publication",
		err,
	)
}

func (execution *guestHandlerExecution) connectivity(
	ctx context.Context,
	phase guestEvidencePhase,
	operation func(
		context.Context,
		guestPreflight,
	) (receipt.Counters, error),
) error {
	if err := guestHandlerStatus(
		ctx,
		"connectivity phase",
		nil,
	); err != nil {
		return err
	}

	counters, err := operation(
		ctx,
		execution.prepared.prepared,
	)

	if status := guestHandlerStatus(
		ctx,
		"connectivity phase",
		err,
	); status != nil {
		return status
	}

	return execution.publish(
		ctx,
		guestEvidence{
			phase:    phase,
			mode:     execution.prepared.prepared.mode,
			counters: counters,
		},
	)
}

// prepareRecoveryHold transfers the acquired handle before checking
// the acquisition status, including partial acquisition failures.
func (execution *guestHandlerExecution) prepareRecoveryHold(
	ctx context.Context,
) error {
	hold, err := execution.operations.openRecovery(
		ctx,
		execution.prepared.prepared.external,
	)

	execution.recoveryHold = hold

	if status := guestHandlerStatus(
		ctx,
		"recovery hold acquisition",
		err,
	); status != nil {
		return status
	}

	if hold == nil {
		return guestHandlerStatus(
			ctx,
			"recovery hold acquisition",
			errors.New("missing recovery hold"),
		)
	}

	err = execution.operations.observeCapacity(
		ctx,
		hold,
	)

	return guestHandlerStatus(
		ctx,
		"capacity telemetry observation",
		err,
	)
}

func (execution *guestHandlerExecution) recovery(
	ctx context.Context,
) error {
	if err := guestHandlerStatus(
		ctx,
		"transport recovery",
		nil,
	); err != nil {
		return err
	}

	if execution.prepared.prepared.mode == profile.ModeCapacity {
		if err := execution.prepareRecoveryHold(ctx); err != nil {
			return err
		}
	}

	result, err := execution.operations.recoverTransport(
		ctx,
		execution.prepared.prepared,
		execution.recoveryHold,
	)

	if status := guestHandlerStatus(
		ctx,
		"transport recovery",
		err,
	); status != nil {
		return status
	}

	if err := closeGuestHandlerResource(
		ctx,
		"recovery hold release",
		&execution.recoveryHold,
		execution.operations.closeRecovery,
	); err != nil {
		return err
	}

	return execution.publish(
		ctx,
		guestEvidence{
			phase:   guestEvidenceRecovery,
			mode:    execution.prepared.prepared.mode,
			elapsed: result.elapsed,
		},
	)
}

// complete prepares local completion before allowing the shutdown
// coordinator to publish the final canonical receipt.
func (execution *guestHandlerExecution) complete(
	ctx context.Context,
	value receipt.Receipt,
) (resultErr error) {
	defer func() {
		execution.completionErr = errors.Join(
			execution.completionErr,
			resultErr,
		)
	}()

	if ctx == nil || execution.completionAttempted {
		return errors.Join(
			errGuestHandler,
			errors.New("invalid completion callback"),
		)
	}

	execution.completionAttempted = true

	if err := guestHandlerStatus(
		ctx,
		"shutdown completion",
		nil,
	); err != nil {
		return err
	}

	if _, err := receipt.Encode(value); err != nil ||
		value.Kind != receipt.GuestAccepted {
		return guestHandlerStatus(
			ctx,
			"shutdown completion",
			receipt.ErrInvalidReceipt,
		)
	}

	if err := closeGuestHandlerResource(
		ctx,
		"managed service completion",
		&execution.service,
		execution.operations.closeService,
	); err != nil {
		return err
	}

	if err := execution.publish(
		ctx,
		guestEvidence{
			phase:      guestEvidenceShutdown,
			mode:       execution.prepared.prepared.mode,
			completion: value,
		},
	); err != nil {
		return err
	}

	execution.completion = value

	return nil
}

func (execution *guestHandlerExecution) shutdown(
	ctx context.Context,
) error {
	if err := guestHandlerStatus(
		ctx,
		"shutdown coordination",
		nil,
	); err != nil {
		return err
	}

	result, err := execution.operations.shutdown(
		ctx,
		execution.prepared,
		execution.complete,
	)

	execution.shutdownHold = result.pendingHold

	if status := guestHandlerStatus(
		ctx,
		"shutdown coordination",
		errors.Join(err, execution.completionErr),
	); status != nil {
		return status
	}

	if execution.completion.Kind != receipt.GuestAccepted ||
		execution.completion != result.completion ||
		execution.shutdownHold != nil ||
		execution.service != nil {
		return guestHandlerStatus(
			ctx,
			"shutdown coordination",
			errors.New("incomplete guest shutdown"),
		)
	}

	return nil
}

func (execution *guestHandlerExecution) run(
	ctx context.Context,
) error {
	if err := execution.connectivity(
		ctx,
		guestEvidenceInitial,
		execution.operations.initial,
	); err != nil {
		return err
	}

	if err := execution.recovery(ctx); err != nil {
		return err
	}

	if err := execution.connectivity(
		ctx,
		guestEvidenceRecovered,
		execution.operations.recovered,
	); err != nil {
		return err
	}

	return execution.shutdown(ctx)
}

// runGuestHandlerWith owns one guest acceptance execution.
//
// Successful completion requires all mandatory phases, acknowledged
// resource release, and publication of final local evidence before
// the canonical completion receipt.
func runGuestHandlerWith(
	ctx context.Context,
	mode profile.Mode,
	settings profile.GuestProfile,
	streams guestNativePreflightStreams,
	operations guestHandlerOperations,
) (resultErr error) {
	if ctx == nil ||
		(mode != profile.ModeStandard && mode != profile.ModeCapacity) ||
		!streams.valid() || !operations.valid() {
		return errInvalidGuestHandler
	}

	if err := guestHandlerStatus(
		ctx,
		"guest preflight",
		nil,
	); err != nil {
		return err
	}

	execution := guestHandlerExecution{
		operations: operations,
	}

	defer func() {
		resultErr = errors.Join(
			resultErr,
			execution.cleanup(ctx),
		)
	}()

	prepared, err := operations.prepare(
		ctx,
		mode,
		settings,
		streams,
	)

	execution.prepared = prepared
	execution.service = prepared.prepared.service

	if status := guestHandlerStatus(
		ctx,
		"guest preflight",
		err,
	); status != nil {
		return status
	}

	if execution.service == nil ||
		prepared.prepared.mode != mode ||
		prepared.prepared.reportDirectory == "" {
		return guestHandlerStatus(
			ctx,
			"guest preflight",
			errors.New("incomplete guest preflight"),
		)
	}

	return execution.run(ctx)
}
