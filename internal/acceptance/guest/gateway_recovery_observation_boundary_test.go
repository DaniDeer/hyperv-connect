package guest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestGuestGatewayRecoveryObservationLatePositiveResponse(t *testing.T) {
	tests := []struct {
		name     string
		expected guestGatewayRecoveryState
	}{
		{
			name:     "restoration",
			expected: guestGatewayRecoveryReachable,
		},
		{
			name:     "interruption",
			expected: guestGatewayRecoveryUnavailable,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := newGuestGatewayRecoveryTestContext(t)
			defer cancel()

			fixture := guestGatewayRecoveryTestFixture{}

			attempts := 0

			probe := func(execution context.Context) (
				guestGatewayRecoveryState,
				error,
			) {
				attempts++

				fixture.operations = append(
					fixture.operations,
					"probe",
				)

				if attempts == 1 {
					<-execution.Done()

					// This response arrived too late to prove
					// either restoration or interruption.
					return guestGatewayRecoveryReachable, nil
				}

				if attempts == 2 {
					return test.expected, nil
				}

				return 0, errors.New("unexpected additional attempt")
			}

			err := waitForGuestGatewayRecoveryWith(
				ctx,
				test.expected,
				probe,
				fixture.wait,
			)

			if err != nil || attempts != 2 {
				t.Fatalf("late positive response: attempts=%d err=%v",
					attempts, err)
			}

			verifyGuestGatewayRecoveryOperations(
				t,
				&fixture,
				"probe", "wait", "probe",
			)
		})
	}
}

func TestGuestGatewayRecoveryObservationUnavailableAfterAttemptTimeout(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	defer cancel()

	fixture := guestGatewayRecoveryTestFixture{}

	probe := func(execution context.Context) (
		guestGatewayRecoveryState,
		error,
	) {
		fixture.operations = append(
			fixture.operations,
			"probe",
		)

		<-execution.Done()

		if !errors.Is(
			execution.Err(),
			context.DeadlineExceeded,
		) {
			return 0, errors.New("unexpected attempt cancellation")
		}

		// The adapter explicitly confirms that the expected
		// response could not be obtained within the attempt.
		return guestGatewayRecoveryUnavailable, nil
	}

	started := time.Now()

	err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryUnavailable,
		probe,
		fixture.wait,
	)

	if err != nil {
		t.Fatalf("confirmed attempt timeout: %v", err)
	}

	if elapsed := time.Since(started); elapsed < 2*time.Second {
		t.Fatalf("attempt completed prematurely: %v", elapsed)
	}

	verifyGuestGatewayRecoveryOperations(t, &fixture, "probe")

	if ctx.Err() != nil {
		t.Fatalf("attempt timeout cancelled the overall context: %v",
			ctx.Err())
	}
}

func TestGuestGatewayRecoveryObservationAttemptFailureIsNotInterruption(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	defer cancel()

	fixture := guestGatewayRecoveryTestFixture{
		probeFailure: context.DeadlineExceeded,
	}

	err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryUnavailable,
		fixture.probe,
		fixture.wait,
	)

	if !errors.Is(err, errGuestGatewayRecoveryObservation) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("operational timeout accepted as interruption: %v",
			err)
	}

	verifyGuestGatewayRecoveryOperations(t, &fixture, "probe")
}

func TestGuestGatewayRecoveryObservationCombinedWaitFailure(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	defer cancel()

	failure := errors.New("retry wait operation failed")

	fixture := guestGatewayRecoveryTestFixture{
		states: []guestGatewayRecoveryState{
			guestGatewayRecoveryUnavailable,
		},
		waitFailure: failure,
		cancelWait:  cancel,
	}

	err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryReachable,
		fixture.probe,
		fixture.wait,
	)

	if !errors.Is(err, errGuestGatewayRecoveryObservation) ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, failure) {
		t.Fatalf("combined retry failure: %v", err)
	}

	if !strings.Contains(err.Error(), "gateway retry wait") {
		t.Fatalf("missing retry diagnostic: %v", err)
	}

	verifyGuestGatewayRecoveryOperations(t, &fixture, "probe", "wait")
}

func TestGuestGatewayRecoveryObservationLateOverallObservation(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		100*time.Millisecond,
	)
	defer cancel()

	fixture := guestGatewayRecoveryTestFixture{}

	probe := func(execution context.Context) (
		guestGatewayRecoveryState,
		error,
	) {
		fixture.operations = append(
			fixture.operations,
			"probe",
		)

		<-execution.Done()

		return guestGatewayRecoveryUnavailable, nil
	}

	err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryUnavailable,
		probe,
		fixture.wait,
	)

	if !errors.Is(err, errGuestGatewayRecoveryObservation) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("late overall observation accepted: %v", err)
	}

	verifyGuestGatewayRecoveryOperations(t, &fixture, "probe")
}

func TestGuestGatewayRecoveryObservationOverallDeadlineDuringWait(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		100*time.Millisecond,
	)
	defer cancel()

	fixture := guestGatewayRecoveryTestFixture{
		states: []guestGatewayRecoveryState{
			guestGatewayRecoveryReachable,
		},
	}

	wait := func(execution context.Context, delay time.Duration) error {
		fixture.operations = append(
			fixture.operations,
			"wait",
		)

		if delay != time.Second {
			t.Fatalf("unexpected retry delay: %v", delay)
		}

		<-execution.Done()

		// A late successful wait must not initiate another probe.
		return nil
	}

	err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryUnavailable,
		fixture.probe,
		wait,
	)

	if !errors.Is(err, errGuestGatewayRecoveryObservation) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired retry wait was accepted: %v", err)
	}

	verifyGuestGatewayRecoveryOperations(t, &fixture, "probe", "wait")
}

func TestGuestGatewayRecoveryObservationDelayedDeadlineNotification(t *testing.T) {
	ctx := guestTransportRecoveryDelayedDeadlineContext{
		Context:  context.WithoutCancel(t.Context()),
		deadline: time.Now().Add(-time.Second),
	}

	fixture := guestGatewayRecoveryTestFixture{}

	err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryUnavailable,
		fixture.probe,
		fixture.wait,
	)

	if !errors.Is(err, errGuestGatewayRecoveryObservation) ||
		!errors.Is(err, context.DeadlineExceeded) ||
		len(fixture.operations) != 0 {
		t.Fatalf("invalid delayed deadline: err=%v operations=%v",
			err, fixture.operations)
	}
}

func TestGuestGatewayRecoveryObservationInconsistentResult(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	defer cancel()

	failure := errors.New("gateway adapter returned inconsistent result")

	fixture := guestGatewayRecoveryTestFixture{}

	probe := func(context.Context) (
		guestGatewayRecoveryState,
		error,
	) {
		fixture.operations = append(
			fixture.operations,
			"probe",
		)

		return guestGatewayRecoveryUnavailable, failure
	}

	err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryUnavailable,
		probe,
		fixture.wait,
	)

	if !errors.Is(err, errGuestGatewayRecoveryObservation) ||
		!errors.Is(err, failure) {
		t.Fatalf("inconsistent observation accepted: %v", err)
	}

	verifyGuestGatewayRecoveryOperations(t, &fixture, "probe")
}
