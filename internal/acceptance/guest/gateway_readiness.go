package guest

import (
	"context"
	"errors"
	"time"
)

const (
	guestGatewayReadinessTimeout     = 120 * time.Second
	guestGatewayReadinessHTTPTimeout = 2 * time.Second
	guestGatewayReadinessInterval    = time.Second
)

var errGuestGatewayReadiness = errors.New(
	"guest gateway readiness failed",
)

// guestGatewayReadinessOperations separates service state observation,
// gateway protocol validation, and cancellable retry scheduling.
type guestGatewayReadinessOperations struct {
	observeService func(context.Context) (guestServiceState, error)
	probeHTTP      func(context.Context) error
	wait           func(context.Context, time.Duration) error
}

func (ops guestGatewayReadinessOperations) valid() bool {
	return ops.observeService != nil &&
		ops.probeHTTP != nil &&
		ops.wait != nil
}

// guestGatewayServiceReady requires an independently observed
// loaded, running, and successful service.
func guestGatewayServiceReady(state guestServiceState) bool {
	return state.loadState == "loaded" &&
		state.activeState == "active" &&
		state.subState == "running" &&
		state.result == "success"
}

// guestGatewayReadinessStatus rejects cancellation and expired
// deadlines even if a context timer has not yet been dispatched.
func guestGatewayReadinessStatus(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if deadline, ok := ctx.Deadline(); ok &&
		!time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}

	return nil
}

// probeGuestGatewayReadinessHTTP bounds one HTTP readiness attempt
// independently of the remaining overall readiness budget.
func probeGuestGatewayReadinessHTTP(
	ctx context.Context,
	probe func(context.Context) error,
) error {
	attempt, cancel := context.WithTimeout(
		ctx,
		guestGatewayReadinessHTTPTimeout,
	)
	defer cancel()

	if err := guestGatewayReadinessStatus(attempt); err != nil {
		return err
	}

	err := probe(attempt)

	return errors.Join(
		err,
		guestGatewayReadinessStatus(attempt),
	)
}

// waitForGuestGatewayWith establishes readiness only after observing
// a running service and a successfully validated gateway response.
//
// The overall budget and individual HTTP attempts must respect
// cancellation and earlier parent context deadlines.
func waitForGuestGatewayWith(
	ctx context.Context,
	timeout time.Duration,
	ops guestGatewayReadinessOperations,
) error {
	if ctx == nil ||
		timeout <= 0 ||
		timeout > guestGatewayReadinessTimeout ||
		!ops.valid() {
		return errGuestGatewayReadiness
	}

	bounded, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var lastHTTP error

	for {
		if status := guestGatewayReadinessStatus(bounded); status != nil {
			return errors.Join(
				errGuestGatewayReadiness,
				lastHTTP,
				status,
			)
		}

		state, err := ops.observeService(bounded)

		if status := guestGatewayReadinessStatus(bounded); err != nil ||
			status != nil {
			return errors.Join(
				errGuestGatewayReadiness,
				lastHTTP,
				err,
				status,
			)
		}

		if guestGatewayServiceReady(state) {
			lastHTTP = probeGuestGatewayReadinessHTTP(
				bounded,
				ops.probeHTTP,
			)

			if status := guestGatewayReadinessStatus(bounded); status != nil {
				return errors.Join(
					errGuestGatewayReadiness,
					lastHTTP,
					status,
				)
			}

			if lastHTTP == nil {
				return nil
			}
		}

		err = ops.wait(
			bounded,
			guestGatewayReadinessInterval,
		)

		if status := guestGatewayReadinessStatus(bounded); err != nil ||
			status != nil {
			return errors.Join(
				errGuestGatewayReadiness,
				lastHTTP,
				err,
				status,
			)
		}
	}
}
