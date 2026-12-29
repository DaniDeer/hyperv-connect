package host

import (
	"context"
	"crypto/sha256"
	"errors"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/hostevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/shutdown"
)

const (
	hostShutdownReceiptTimeout = 300 * time.Second
	hostShutdownPublishTimeout = 30 * time.Second
)

var errHostShutdownCoordinationUnavailable = errors.New(
	"host shutdown: coordination unavailable",
)

// hostShutdownVerified represents one qualified final evidence
// observation retained throughout receipt correlation.
type hostShutdownVerified interface {
	ConsoleDigest() [sha256.Size]byte
	CorrelateGuestCounters(receipt.Counters) error
}

// hostShutdownOperations binds the independently qualified shutdown
// components without duplicating their validation responsibilities.
type hostShutdownOperations struct {
	waitForBaseline func(context.Context) (hostShutdownBaseline, error)

	waitForActive func(
		context.Context,
		hostShutdownBaseline,
		time.Time,
	) (hostShutdownActive, error)

	input       operator.ByteInput
	output      operator.LineOutput
	termination *hostTermination

	verifyFinal func(
		hostevidence.ShutdownExpectation,
	) (hostShutdownVerified, error)

	publishExit func(
		process.ExitResult,
		[sha256.Size]byte,
	) error

	now func() time.Time
}

func (o hostShutdownOperations) valid() bool {
	return o.waitForBaseline != nil &&
		o.waitForActive != nil &&
		o.input != nil &&
		o.output != nil &&
		o.termination.valid() &&
		o.verifyFinal != nil &&
		o.publishExit != nil &&
		o.now != nil
}

// hostShutdownCoordinator serializes the shutdown operations and
// their corresponding shared state machine transitions.
type hostShutdownCoordinator struct {
	runID      string
	state      *shutdown.Host
	operations hostShutdownOperations
	offline    hostOfflineShutdownObservation
}

// newHostShutdownCoordinator creates a shutdown coordinator for one
// correlated acceptance run.
func newHostShutdownCoordinator(
	runID string,
	operations hostShutdownOperations,
) (*hostShutdownCoordinator, error) {
	if !operations.valid() ||
		operations.termination.interruptAttempted ||
		operations.termination.cleanupStarted {
		return nil, errHostShutdownCoordinationUnavailable
	}

	state, err := shutdown.NewHost(runID)
	if err != nil {
		return nil, err
	}

	return &hostShutdownCoordinator{
		runID:      runID,
		state:      state,
		operations: operations,
	}, nil
}

// run executes one complete shutdown sequence.
//
// A successful result represents completed shutdown acceptance,
// not independent qualification of all host acceptance modes.
//
// A failed operation invalidates the run and independently cleans up
// the acquired host process.
func (c *hostShutdownCoordinator) run(
	ctx context.Context,
) (result hostShutdownVerified, err error) {
	if c == nil ||
		c.state == nil ||
		!c.operations.valid() {
		return nil, errHostShutdownCoordinationUnavailable
	}

	if c.state.State() != shutdown.HostAwaitInactiveBaseline {
		return nil, shutdown.ErrInvalidTransition
	}

	defer func() { //nolint:contextcheck // Failure cleanup owns independent deadlines.
		if err == nil {
			return
		}

		result = nil

		if c.state.State() != shutdown.HostFailed {
			err = errors.Join(err, c.state.Fail())
		}

		err = errors.Join(
			err,
			c.operations.termination.cleanup(),
		)
	}()

	if ctx == nil {
		return nil, errHostShutdownCoordinationUnavailable
	}

	active, err := c.prepareShutdown(ctx)
	if err != nil {
		return nil, err
	}

	exit, err := c.terminateHost(ctx)
	if err != nil {
		return nil, err
	}

	verified, err := c.verifyAndPublish(ctx, active, exit)
	if err != nil {
		return nil, err
	}

	if err := c.completeShutdown(ctx, verified); err != nil {
		return nil, err
	}

	return verified, nil
}

// liveStatus observes the current acceptance context and the completion
// signal belonging to the acquired host process.
func (c *hostShutdownCoordinator) liveStatus(
	ctx context.Context,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if c.operations.termination.exited() {
		return operator.ErrObservedProcessExited
	}

	return nil
}

// readReceipt observes one bounded receipt with or without a live
// process completion signal, according to the current shutdown phase.
func (c *hostShutdownCoordinator) readReceipt(
	ctx context.Context,
	done <-chan struct{},
) (receipt.Receipt, error) {
	bounded, cancel := context.WithTimeout(
		ctx,
		hostShutdownReceiptTimeout,
	)
	defer cancel()

	return operator.ReadReceipt(
		bounded,
		done,
		c.operations.input,
	)
}

// publishReceipt emits one canonical receipt within its publication
// observation deadline.
func (c *hostShutdownCoordinator) publishReceipt(
	ctx context.Context,
	done <-chan struct{},
	value receipt.Receipt,
) error {
	bounded, cancel := context.WithTimeout(
		ctx,
		hostShutdownPublishTimeout,
	)
	defer cancel()

	return operator.WriteReceipt(
		bounded,
		done,
		c.operations.output,
		value,
	)
}
