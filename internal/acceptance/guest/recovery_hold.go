package guest

import (
	"context"
	"errors"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

const (
	guestRecoveryHoldReleaseTimeout = 10 * time.Second
	guestRecoveryHoldCleanupTimeout = 10 * time.Second
)

var (
	errGuestRecoveryHold = errors.New(
		"guest recovery held flow operation failed",
	)

	errInvalidGuestRecoveryHoldCounters = errors.New(
		"invalid guest recovery held flow counters",
	)

	errGuestRecoveryHoldPrematureCompletion = errors.New(
		"guest recovery hold completed without coordinated release",
	)
)

// guestRecoveryHeldFlow binds an exclusively acquired pair
// of TCP and UDP flows.
//
// Counters may be inspected before worker ownership transfer.
// After transfer, only the worker may operate on the flow.
type guestRecoveryHeldFlow struct {
	counters func() receipt.Counters

	holdForRecovery func(
		context.Context,
		<-chan struct{},
	) error

	closeFlow func() error
}

func (flow guestRecoveryHeldFlow) valid() bool {
	return flow.counters != nil &&
		flow.holdForRecovery != nil &&
		flow.closeFlow != nil
}

type guestRecoveryHoldAcquire func(
	context.Context,
	networkprobe.ExternalProbeSettings,
) (guestRecoveryHeldFlow, error)

// guestRecoveryHold coordinates one exclusively owned recovery
// worker. It must not be copied after acquisition.
//
// Coordinator lifecycle methods require sequential ownership.
// A worker may independently complete while the coordinator
// performs recovery observations.
//
// Only the worker writes result. Closing done publishes result
// to the coordinator after all socket closure operations finish.
type guestRecoveryHold struct {
	release chan struct{}
	done    chan struct{}
	cancel  context.CancelFunc

	releaseRequested bool
	result           error
}

func (hold *guestRecoveryHold) valid() bool {
	return hold != nil &&
		hold.release != nil &&
		hold.done != nil &&
		hold.cancel != nil
}

// guestRecoveryHoldStatus preserves worker failures and cancellation.
func guestRecoveryHoldStatus(
	ctx context.Context,
	operationErr error,
) error {
	contextErr := ctx.Err()

	if operationErr == nil && contextErr == nil {
		return nil
	}

	return errors.Join(
		errGuestRecoveryHold,
		operationErr,
		contextErr,
	)
}

// validGuestRecoveryHoldCounters verifies the initial single
// validated DNS exchange before transferring socket ownership.
func validGuestRecoveryHoldCounters(counters receipt.Counters) bool {
	return counters.SentDatagrams == 1 &&
		counters.ReceivedDatagrams == 1 &&
		counters.SentBytes > 0 &&
		counters.ReceivedBytes > 0
}

// discardGuestRecoveryHeldFlow releases any partially acquired
// resource while preserving acquisition and cleanup failures.
func discardGuestRecoveryHeldFlow(
	ctx context.Context,
	flow guestRecoveryHeldFlow,
	cause error,
) error {
	var closeErr error

	if flow.closeFlow != nil {
		closeErr = flow.closeFlow()
	}

	return errors.Join(
		errGuestRecoveryHold,
		cause,
		closeErr,
		ctx.Err(),
	)
}

// openGuestRecoveryHoldWith acquires and validates held flows,
// then transfers exclusive ownership to a recovery worker.
//
// Acquisition failure must release partially acquired resources.
func openGuestRecoveryHoldWith(
	ctx context.Context,
	settings networkprobe.ExternalProbeSettings,
	acquire guestRecoveryHoldAcquire,
) (*guestRecoveryHold, error) {
	if ctx == nil || !settings.Valid() || acquire == nil {
		return nil, errGuestRecoveryHold
	}

	if err := guestRecoveryHoldStatus(ctx, nil); err != nil {
		return nil, err
	}

	flow, err := acquire(ctx, settings)

	if err != nil || ctx.Err() != nil || !flow.valid() {
		return nil, discardGuestRecoveryHeldFlow(
			ctx,
			flow,
			err,
		)
	}

	counters := flow.counters()

	if ctx.Err() != nil {
		return nil, discardGuestRecoveryHeldFlow(ctx, flow, nil)
	}

	if !validGuestRecoveryHoldCounters(counters) {
		return nil, discardGuestRecoveryHeldFlow(
			ctx,
			flow,
			errInvalidGuestRecoveryHoldCounters,
		)
	}

	execution, cancel := context.WithCancel(ctx)

	hold := &guestRecoveryHold{
		release: make(chan struct{}),
		done:    make(chan struct{}),
		cancel:  cancel,
	}

	go hold.run(execution, flow)

	return hold, nil
}

// run owns the flow exclusively until its closure completes.
// The coordinator never closes the underlying sockets directly.
func (hold *guestRecoveryHold) run(
	ctx context.Context,
	flow guestRecoveryHeldFlow,
) {
	defer close(hold.done)
	defer hold.cancel()

	err := ctx.Err()

	if err == nil {
		err = flow.holdForRecovery(ctx, hold.release)
	}

	if err == nil {
		select {
		case <-hold.release:

		default:
			err = errGuestRecoveryHoldPrematureCompletion
		}
	}

	closeErr := flow.closeFlow()

	hold.result = guestRecoveryHoldStatus(
		ctx,
		errors.Join(err, closeErr),
	)
}

// Done closes only after the worker finishes and releases its
// owned resources. It does not indicate successful release.
func (hold *guestRecoveryHold) Done() <-chan struct{} {
	if !hold.valid() {
		return nil
	}

	return hold.done
}

// wait observes the immutable worker result only after the
// completion channel has established its synchronization boundary.
func (hold *guestRecoveryHold) wait(ctx context.Context) error {
	select {
	case <-hold.done:
	case <-ctx.Done():
	}

	select {
	case <-hold.done:
		if ctx.Err() == nil {
			return hold.result
		}

		return errors.Join(
			errGuestRecoveryHold,
			hold.result,
			ctx.Err(),
		)

	default:
		return errors.Join(
			errGuestRecoveryHold,
			ctx.Err(),
		)
	}
}

// Release requests coordinated release and waits for successful
// worker completion and socket closure.
//
// Release must be bounded by its caller context and the fixed
// acknowledgement timeout.
func (hold *guestRecoveryHold) Release(
	ctx context.Context,
) error {
	if ctx == nil || !hold.valid() {
		return errGuestRecoveryHold
	}

	bounded, cancel := context.WithTimeout(
		ctx,
		guestRecoveryHoldReleaseTimeout,
	)
	defer cancel()

	if !hold.releaseRequested && bounded.Err() == nil {
		select {
		case <-hold.done:

		default:
			close(hold.release)
			hold.releaseRequested = true
		}
	}

	return hold.wait(bounded)
}

// Close cancels an outstanding worker and awaits bounded cleanup.
//
// Cleanup must remain possible after parent cancellation.
// Worker and socket closure failures remain observable.
func (hold *guestRecoveryHold) Close(
	ctx context.Context,
) error {
	if ctx == nil || !hold.valid() {
		return errGuestRecoveryHold
	}

	cleanup, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		guestRecoveryHoldCleanupTimeout,
	)
	defer cancel()

	hold.cancel()

	return hold.wait(cleanup)
}
