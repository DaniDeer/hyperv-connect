package guest

import (
	"context"
	"errors"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

const guestShutdownHoldLifetime = 600 * time.Second

var (
	errInvalidGuestShutdownHold = errors.New(
		"invalid guest shutdown held flow",
	)
	errGuestShutdownHold = errors.New(
		"guest shutdown held flow operation failed",
	)
)

// guestShutdownHeldFlow describes exclusively owned shutdown resources.
// Its operations must never execute concurrently.
type guestShutdownHeldFlow struct {
	counters func() receipt.Counters
	observe  func(context.Context) error
	close    func() error
}

func (flow *guestShutdownHeldFlow) valid() bool {
	return flow != nil &&
		flow.counters != nil &&
		flow.observe != nil &&
		flow.close != nil
}

type guestShutdownHoldAcquire func(
	context.Context,
	networkprobe.ExternalProbeSettings,
) (*guestShutdownHeldFlow, error)

// guestShutdownHold coordinates one independently observed shutdown flow.
//
// The coordinating owner serializes handle operations. After Start,
// only the observation worker may access the underlying flow until
// its completion notification has been published.
//
// Socket cleanup must never interrupt an active observation by
// directly closing its sockets.
type guestShutdownHold struct {
	flow *guestShutdownHeldFlow

	ready receipt.Counters

	cancel context.CancelFunc
	done   chan struct{}

	result         receipt.Counters
	observationErr error

	closed   bool
	closeErr error
}

func (hold *guestShutdownHold) valid() bool {
	return hold != nil && hold.flow.valid()
}

func guestShutdownHoldStatus(cause error) error {
	if cause == nil {
		return nil
	}

	return errors.Join(errGuestShutdownHold, cause)
}

func validGuestShutdownInitialCounters(counters receipt.Counters) bool {
	return counters.SentDatagrams == 1 &&
		counters.ReceivedDatagrams == 1 &&
		counters.SentBytes > 0 &&
		counters.ReceivedBytes > 0
}

func validGuestShutdownFinalCounters(
	ready receipt.Counters,
	final receipt.Counters,
) bool {
	return validGuestShutdownInitialCounters(ready) &&
		final.SentDatagrams >= ready.SentDatagrams &&
		final.ReceivedDatagrams == final.SentDatagrams &&
		final.ReceivedDatagrams >= ready.ReceivedDatagrams &&
		final.SentBytes >= ready.SentBytes &&
		final.ReceivedBytes >= ready.ReceivedBytes
}

func discardGuestShutdownHeldFlow(
	flow *guestShutdownHeldFlow,
	cause error,
) error {
	if flow != nil && flow.close != nil {
		cause = errors.Join(cause, flow.close())
	}

	return guestShutdownHoldStatus(cause)
}

func openGuestShutdownHoldWith(
	ctx context.Context,
	settings networkprobe.ExternalProbeSettings,
	acquire guestShutdownHoldAcquire,
) (*guestShutdownHold, error) {
	if ctx == nil || !settings.Valid() || acquire == nil {
		return nil, errInvalidGuestShutdownHold
	}

	if err := guestTransportRecoveryContextError(ctx); err != nil {
		return nil, guestShutdownHoldStatus(err)
	}

	flow, err := acquire(ctx, settings)

	err = errors.Join(err, guestTransportRecoveryContextError(ctx))

	if err != nil {
		return nil, discardGuestShutdownHeldFlow(flow, err)
	}

	if !flow.valid() {
		return nil, discardGuestShutdownHeldFlow(
			flow,
			errInvalidGuestShutdownHold,
		)
	}

	ready := flow.counters()

	err = guestTransportRecoveryContextError(ctx)

	if !validGuestShutdownInitialCounters(ready) {
		err = errors.Join(err, errInvalidGuestShutdownHold)
	}

	if err != nil {
		return nil, discardGuestShutdownHeldFlow(flow, err)
	}

	return &guestShutdownHold{
		flow:  flow,
		ready: ready,
	}, nil
}

// ReadyCounters returns the immutable initial exchange snapshot.
func (hold *guestShutdownHold) ReadyCounters() receipt.Counters {
	if !hold.valid() {
		return receipt.Counters{}
	}

	return hold.ready
}

// Start transfers exclusive flow access to one observation worker.
// The owner calls Start only after successful readiness publication.
func (hold *guestShutdownHold) Start(ctx context.Context) error {
	if ctx == nil || !hold.valid() ||
		hold.closed || hold.done != nil {
		return errInvalidGuestShutdownHold
	}

	if err := guestTransportRecoveryContextError(ctx); err != nil {
		return guestShutdownHoldStatus(err)
	}

	execution, cancel := context.WithTimeout(
		ctx,
		guestShutdownHoldLifetime,
	)

	hold.cancel = cancel
	hold.done = make(chan struct{})

	go hold.run(execution)

	return nil
}

func (hold *guestShutdownHold) run(ctx context.Context) {
	defer close(hold.done)
	defer hold.cancel()

	if err := guestTransportRecoveryContextError(ctx); err != nil {
		hold.observationErr = guestShutdownHoldStatus(err)

		return
	}

	err := hold.flow.observe(ctx)

	err = errors.Join(err, guestTransportRecoveryContextError(ctx))

	if err != nil {
		hold.observationErr = guestShutdownHoldStatus(err)

		return
	}

	counters := hold.flow.counters()

	err = guestTransportRecoveryContextError(ctx)

	if !validGuestShutdownFinalCounters(hold.ready, counters) {
		err = errors.Join(err, errInvalidGuestShutdownHold)
	}

	if err != nil {
		hold.observationErr = guestShutdownHoldStatus(err)

		return
	}

	hold.result = counters
}

// Done returns the observation completion notification.
// Before Start, no completion notification is available.
func (hold *guestShutdownHold) Done() <-chan struct{} {
	if !hold.valid() {
		return nil
	}

	return hold.done
}

func (hold *guestShutdownHold) wait(ctx context.Context) error {
	if err := guestTransportRecoveryContextError(ctx); err != nil {
		return guestShutdownHoldStatus(err)
	}

	select {
	case <-hold.done:
		return guestShutdownHoldStatus(
			guestTransportRecoveryContextError(ctx),
		)

	case <-ctx.Done():
		return guestShutdownHoldStatus(
			guestTransportRecoveryContextError(ctx),
		)
	}
}

// Wait observes the worker result without releasing owned sockets.
// Cancelling the wait does not cancel the underlying observation.
func (hold *guestShutdownHold) Wait(
	ctx context.Context,
) (receipt.Counters, error) {
	if ctx == nil || !hold.valid() || hold.done == nil {
		return receipt.Counters{}, errInvalidGuestShutdownHold
	}

	if err := hold.wait(ctx); err != nil {
		return receipt.Counters{}, err
	}

	if hold.observationErr != nil {
		return receipt.Counters{}, hold.observationErr
	}

	return hold.result, nil
}

// Close cancels an active observation and waits for worker termination
// before releasing the owned sockets exactly once.
//
// An interrupted cleanup wait retains ownership for a subsequent
// cleanup attempt. Close reports cleanup failures independently
// of the observation result.
func (hold *guestShutdownHold) Close(ctx context.Context) error {
	if ctx == nil || !hold.valid() {
		return errInvalidGuestShutdownHold
	}

	if hold.closed {
		return hold.closeErr
	}

	if hold.done != nil {
		hold.cancel()

		if err := hold.wait(ctx); err != nil {
			return err
		}
	}

	if err := guestTransportRecoveryContextError(ctx); err != nil {
		return guestShutdownHoldStatus(err)
	}

	hold.closed = true
	hold.closeErr = guestShutdownHoldStatus(hold.flow.close())

	return hold.closeErr
}
