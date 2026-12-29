package guest

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	guestGatewayRecoveryProbeTimeout = 2 * time.Second
	guestGatewayRecoveryRetryDelay   = time.Second
)

var (
	errInvalidGuestGatewayRecoveryObservation = errors.New(
		"invalid guest gateway recovery observation",
	)
	errGuestGatewayRecoveryObservation = errors.New(
		"guest gateway recovery observation failed",
	)
)

type guestGatewayRecoveryState uint8

const (
	guestGatewayRecoveryReachable guestGatewayRecoveryState = iota + 1
	guestGatewayRecoveryUnavailable
)

func (state guestGatewayRecoveryState) valid() bool {
	return state == guestGatewayRecoveryReachable ||
		state == guestGatewayRecoveryUnavailable
}

type guestGatewayRecoveryProbe func(
	context.Context,
) (guestGatewayRecoveryState, error)

type guestGatewayRecoveryWait func(
	context.Context,
	time.Duration,
) error

func guestGatewayRecoveryObservationStatus(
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
		errGuestGatewayRecoveryObservation,
		fmt.Errorf("%s: %w", stage, failure),
	)
}

// probeGuestGatewayRecoveryObservation owns exactly one attempt
// context and releases it before returning.
//
// An explicit unavailable observation remains valid after an attempt
// timeout while the overall observation budget remains active.
//
// A reachable observation arriving after its attempt deadline is
// inconclusive. The internal zero state indicates that this response
// was discarded and another attempt is required.
func probeGuestGatewayRecoveryObservation(
	ctx context.Context,
	probe guestGatewayRecoveryProbe,
) (guestGatewayRecoveryState, error) {
	execution, cancel := context.WithTimeout(
		ctx,
		guestGatewayRecoveryProbeTimeout,
	)
	defer cancel()

	if err := guestGatewayRecoveryObservationStatus(
		execution,
		"gateway probe",
		nil,
	); err != nil {
		return 0, err
	}

	state, probeErr := probe(execution)

	attemptErr := guestTransportRecoveryContextError(execution)

	if probeErr != nil {
		probeErr = errors.Join(probeErr, attemptErr)
	}

	if err := guestGatewayRecoveryObservationStatus(
		ctx,
		"gateway probe",
		probeErr,
	); err != nil {
		return 0, err
	}

	if !state.valid() {
		return 0, guestGatewayRecoveryObservationStatus(
			ctx,
			"gateway probe",
			errors.New("invalid gateway reachability observation"),
		)
	}

	if attemptErr != nil {
		if !errors.Is(attemptErr, context.DeadlineExceeded) {
			return 0, guestGatewayRecoveryObservationStatus(
				ctx,
				"gateway probe",
				attemptErr,
			)
		}

		if state == guestGatewayRecoveryReachable {
			return 0, nil
		}
	}

	return state, nil
}

// waitForGuestGatewayRecoveryWith observes an explicitly requested
// gateway reachability state within the caller's existing deadline.
//
// An unavailable gateway is a valid observation, not an operational
// failure. The probe adapter must explicitly distinguish these cases.
//
// Each probe receives an independent, bounded child context. Retrying
// never extends the original observation deadline.
func waitForGuestGatewayRecoveryWith(
	ctx context.Context,
	expected guestGatewayRecoveryState,
	probe guestGatewayRecoveryProbe,
	wait guestGatewayRecoveryWait,
) error {
	if ctx == nil || !expected.valid() ||
		probe == nil || wait == nil {
		return errInvalidGuestGatewayRecoveryObservation
	}

	if _, ok := ctx.Deadline(); !ok {
		return errInvalidGuestGatewayRecoveryObservation
	}

	for {
		if err := guestGatewayRecoveryObservationStatus(
			ctx,
			"gateway observation",
			nil,
		); err != nil {
			return err
		}

		state, err := probeGuestGatewayRecoveryObservation(
			ctx,
			probe,
		)
		if err != nil {
			return err
		}

		if err := guestGatewayRecoveryObservationStatus(
			ctx,
			"gateway observation",
			nil,
		); err != nil {
			return err
		}

		if state == expected {
			return nil
		}

		waitErr := wait(
			ctx,
			guestGatewayRecoveryRetryDelay,
		)

		if err := guestGatewayRecoveryObservationStatus(
			ctx,
			"gateway retry wait",
			waitErr,
		); err != nil {
			return err
		}
	}
}
