package guest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/shutdown"
)

const (
	guestShutdownAuthorizationTimeout = 300 * time.Second
	guestShutdownCleanupTimeout       = 10 * time.Second
)

var (
	errInvalidGuestShutdownCoordination = errors.New(
		"invalid guest shutdown coordination",
	)
	errGuestShutdownCoordination = errors.New(
		"guest shutdown coordination failed",
	)
)

type guestShutdownOperations struct {
	read  func(context.Context) (receipt.Receipt, error)
	write func(context.Context, receipt.Receipt) error
	open  func(
		context.Context,
		networkprobe.ExternalProbeSettings,
	) (*guestShutdownHold, error)
	stop func(context.Context) error
}

func (ops guestShutdownOperations) valid() bool {
	return ops.read != nil &&
		ops.write != nil &&
		ops.open != nil &&
		ops.stop != nil
}

// guestShutdownResult exposes completion only after successful publication.
// A pending hold retains ownership when bounded failure cleanup cannot
// acknowledge observation termination.
type guestShutdownResult struct {
	completion  receipt.Receipt
	pendingHold *guestShutdownHold
}

type guestShutdownReadResult struct {
	value receipt.Receipt
	err   error
}

func guestShutdownCoordinationStatus(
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
		errGuestShutdownCoordination,
		fmt.Errorf("%s: %w", stage, failure),
	)
}

func authorizeGuestShutdown(
	ctx context.Context,
	state *shutdown.Guest,
	read func(context.Context) (receipt.Receipt, error),
) error {
	execution, cancel := context.WithTimeout(
		ctx,
		guestShutdownAuthorizationTimeout,
	)
	defer cancel()

	if err := guestShutdownCoordinationStatus(
		execution, "authorization", nil,
	); err != nil {
		return err
	}

	value, err := read(execution)

	if err = guestShutdownCoordinationStatus(
		execution, "authorization", err,
	); err != nil {
		return err
	}

	return guestShutdownCoordinationStatus(
		execution,
		"authorization receipt",
		state.AcceptAuthorization(value),
	)
}

func prepareGuestShutdownHold(
	ctx context.Context,
	state *shutdown.Guest,
	hold *guestShutdownHold,
	write func(context.Context, receipt.Receipt) error,
) error {
	ready, err := state.FlowsAdmitted(hold.ReadyCounters())

	if err = guestShutdownCoordinationStatus(
		ctx, "flow admission", err,
	); err != nil {
		return err
	}

	if err = guestShutdownCoordinationStatus(
		ctx, "readiness publication", write(ctx, ready),
	); err != nil {
		return err
	}

	if err = state.ReadyPublished(ready); err != nil {
		return guestShutdownCoordinationStatus(
			ctx, "readiness receipt", err,
		)
	}

	return guestShutdownCoordinationStatus(
		ctx, "observation start", hold.Start(ctx),
	)
}

// receiveGuestShutdownStopped overlaps bounded receipt input with
// independent transport observation. Only this coordinating owner
// accesses the hold, and no receipt input worker is abandoned.
func receiveGuestShutdownStopped(
	ctx context.Context,
	hold *guestShutdownHold,
	read func(context.Context) (receipt.Receipt, error),
) (receipt.Receipt, error) {
	execution, cancel := context.WithCancel(ctx)
	defer cancel()

	received := make(chan guestShutdownReadResult, 1)

	go func(inputContext context.Context) {
		value, err := read(inputContext)

		received <- guestShutdownReadResult{
			value: value,
			err:   err,
		}
	}(execution)

	var result guestShutdownReadResult

	select {
	case result = <-received:

	case <-hold.Done():
		_, err := hold.Wait(ctx)

		if err != nil {
			cancel()
			result = <-received

			return receipt.Receipt{}, errors.Join(err, result.err)
		}

		result = <-received

	case <-ctx.Done():
		cancel()
		result = <-received

		return receipt.Receipt{}, errors.Join(
			ctx.Err(),
			result.err,
		)
	}

	return result.value, result.err
}

func verifyGuestShutdownTransport(
	ctx context.Context,
	state *shutdown.Guest,
	hold *guestShutdownHold,
	read func(context.Context) (receipt.Receipt, error),
) error {
	stopped, err := receiveGuestShutdownStopped(ctx, hold, read)

	if err = guestShutdownCoordinationStatus(
		ctx, "host shutdown receipt", err,
	); err != nil {
		return err
	}

	if err = state.AcceptHostStopped(stopped); err != nil {
		return guestShutdownCoordinationStatus(
			ctx, "host receipt correlation", err,
		)
	}

	counters, err := hold.Wait(ctx)

	if err = guestShutdownCoordinationStatus(
		ctx, "transport loss", err,
	); err != nil {
		return err
	}

	return guestShutdownCoordinationStatus(
		ctx,
		"transport evidence",
		state.TransportLossObserved(counters),
	)
}

func releaseGuestShutdownSockets(
	ctx context.Context,
	state *shutdown.Guest,
	hold *guestShutdownHold,
) error {
	if err := guestShutdownCoordinationStatus(
		ctx, "socket release", hold.Close(ctx),
	); err != nil {
		return err
	}

	return guestShutdownCoordinationStatus(
		ctx, "socket release confirmation", state.SocketsReleased(),
	)
}

func completeGuestShutdown(
	ctx context.Context,
	state *shutdown.Guest,
	ops guestShutdownOperations,
) (receipt.Receipt, error) {
	if err := guestShutdownCoordinationStatus(
		ctx, "service shutdown", nil,
	); err != nil {
		return receipt.Receipt{}, err
	}

	if err := guestShutdownCoordinationStatus(
		ctx, "service shutdown", ops.stop(ctx),
	); err != nil {
		return receipt.Receipt{}, err
	}

	value, err := state.ServiceStopped()

	if err = guestShutdownCoordinationStatus(
		ctx, "service shutdown confirmation", err,
	); err != nil {
		return receipt.Receipt{}, err
	}

	execution, cancel := context.WithTimeout(
		ctx,
		guestShutdownAuthorizationTimeout,
	)
	defer cancel()

	if err = guestShutdownCoordinationStatus(
		execution, "completion publication", nil,
	); err != nil {
		return receipt.Receipt{}, err
	}

	if err = guestShutdownCoordinationStatus(
		execution, "completion publication", ops.write(execution, value),
	); err != nil {
		return receipt.Receipt{}, err
	}

	if err = state.CompletionPublished(value); err != nil {
		return receipt.Receipt{}, guestShutdownCoordinationStatus(
			execution, "completion confirmation", err,
		)
	}

	return value, nil
}

func cleanupGuestShutdownHold(
	ctx context.Context,
	hold *guestShutdownHold,
) error {
	cleanup, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		guestShutdownCleanupTimeout,
	)
	defer cancel()

	return guestShutdownCoordinationStatus(
		cleanup, "failure cleanup", hold.Close(cleanup),
	)
}

func runGuestShutdownWith(
	ctx context.Context,
	settings networkprobe.ExternalProbeSettings,
	ops guestShutdownOperations,
) (result guestShutdownResult, resultErr error) {
	if ctx == nil || !settings.Valid() || !ops.valid() {
		return guestShutdownResult{}, errInvalidGuestShutdownCoordination
	}

	state := shutdown.NewGuest()

	var hold *guestShutdownHold

	defer func() {
		if resultErr == nil {
			return
		}

		_ = state.Fail()

		if hold == nil || hold.closed {
			return
		}

		resultErr = errors.Join(
			resultErr,
			cleanupGuestShutdownHold(ctx, hold),
		)

		if !hold.closed {
			result.pendingHold = hold
		}
	}()

	if err := authorizeGuestShutdown(ctx, state, ops.read); err != nil {
		return guestShutdownResult{}, err
	}

	execution, cancel := context.WithTimeout(
		ctx,
		guestShutdownHoldLifetime,
	)
	defer cancel()

	var err error

	hold, err = ops.open(execution, settings)

	if err = guestShutdownCoordinationStatus(
		execution, "flow acquisition", err,
	); err != nil {
		return guestShutdownResult{}, err
	}

	if !hold.valid() {
		return guestShutdownResult{}, guestShutdownCoordinationStatus(
			execution, "flow ownership", errInvalidGuestShutdownHold,
		)
	}

	if err = prepareGuestShutdownHold(
		execution, state, hold, ops.write,
	); err != nil {
		return guestShutdownResult{}, err
	}

	if err = verifyGuestShutdownTransport(
		execution, state, hold, ops.read,
	); err != nil {
		return guestShutdownResult{}, err
	}

	if err = releaseGuestShutdownSockets(
		execution, state, hold,
	); err != nil {
		return guestShutdownResult{}, err
	}

	value, err := completeGuestShutdown(ctx, state, ops)

	if err != nil {
		return guestShutdownResult{}, err
	}

	return guestShutdownResult{
		completion: value,
	}, nil
}
