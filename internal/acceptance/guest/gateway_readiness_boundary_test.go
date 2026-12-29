package guest

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestGuestGatewayReadinessCombinedObservationFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	failure := errors.New("injected observation failure")

	ops := newGuestGatewayReadinessTestOperations(t)

	ops.observeService = func(
		context.Context,
	) (guestServiceState, error) {
		cancel()

		return guestServiceLifecycleActiveState(), failure
	}

	ops.probeHTTP = func(context.Context) error {
		t.Fatal("failed observation reached HTTP readiness")

		return nil
	}

	err := waitForGuestGatewayWith(
		ctx,
		guestGatewayReadinessTimeout,
		ops,
	)

	if !errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, failure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("combined observation failure: %v", err)
	}
}

func TestGuestGatewayReadinessCombinedHTTPFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	failure := errors.New("injected HTTP failure")

	ops := newGuestGatewayReadinessTestOperations(t)

	ops.probeHTTP = func(context.Context) error {
		cancel()

		return failure
	}

	err := waitForGuestGatewayWith(
		ctx,
		guestGatewayReadinessTimeout,
		ops,
	)

	if !errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, failure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("combined HTTP failure: %v", err)
	}
}

func TestGuestGatewayReadinessCombinedWaitFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	httpFailure := errors.New("injected HTTP failure")
	waitFailure := errors.New("injected wait failure")

	ops := newGuestGatewayReadinessTestOperations(t)

	ops.probeHTTP = func(context.Context) error {
		return httpFailure
	}

	ops.wait = func(
		context.Context,
		time.Duration,
	) error {
		cancel()

		return waitFailure
	}

	err := waitForGuestGatewayWith(
		ctx,
		guestGatewayReadinessTimeout,
		ops,
	)

	if !errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, httpFailure) ||
		!errors.Is(err, waitFailure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("combined readiness wait failure: %v", err)
	}
}

func TestGuestGatewayReadinessCancellationDuringWait(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	failure := errors.New("injected HTTP failure")
	observations := 0

	ops := newGuestGatewayReadinessTestOperations(t)

	ops.observeService = func(
		context.Context,
	) (guestServiceState, error) {
		observations++

		return guestServiceLifecycleActiveState(), nil
	}

	ops.probeHTTP = func(context.Context) error {
		return failure
	}

	ops.wait = func(
		context.Context,
		time.Duration,
	) error {
		cancel()

		return nil
	}

	err := waitForGuestGatewayWith(
		ctx,
		guestGatewayReadinessTimeout,
		ops,
	)

	if observations != 1 ||
		!errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, failure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf(
			"cancelled retry: observations=%d err=%v",
			observations, err,
		)
	}
}

func TestGuestGatewayReadinessEarlierLiveParentDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		time.Second,
	)
	defer cancel()

	expected, ok := ctx.Deadline()
	if !ok {
		t.Fatal("parent context has no deadline")
	}

	observations := 0
	probes := 0

	ops := newGuestGatewayReadinessTestOperations(t)

	ops.observeService = func(
		execution context.Context,
	) (guestServiceState, error) {
		observations++

		deadline, ok := execution.Deadline()
		if !ok || !deadline.Equal(expected) {
			t.Fatal("service observation replaced earlier parent deadline")
		}

		return guestServiceLifecycleActiveState(), nil
	}

	ops.probeHTTP = func(execution context.Context) error {
		probes++

		deadline, ok := execution.Deadline()
		if !ok || !deadline.Equal(expected) {
			t.Fatal("HTTP attempt replaced earlier parent deadline")
		}

		return nil
	}

	err := waitForGuestGatewayWith(
		ctx,
		guestGatewayReadinessTimeout,
		ops,
	)

	if err != nil || observations != 1 || probes != 1 {
		t.Fatalf(
			"parent deadline: observations=%d probes=%d err=%v",
			observations, probes, err,
		)
	}
}

// A successful return from an expired HTTP attempt must not establish
// readiness. The next attempt receives a fresh bounded context.
func TestGuestGatewayReadinessHTTPAttemptTimeoutRetry(t *testing.T) {
	var operations []string
	attempts := 0

	ops := newGuestGatewayReadinessTestOperations(t)

	ops.observeService = func(
		context.Context,
	) (guestServiceState, error) {
		operations = append(operations, "service")

		return guestServiceLifecycleActiveState(), nil
	}

	ops.probeHTTP = func(attempt context.Context) error {
		operations = append(operations, "http")

		attempts++

		if attempts == 1 {
			<-attempt.Done()

			if !errors.Is(attempt.Err(), context.DeadlineExceeded) {
				t.Fatalf("unexpected HTTP attempt status: %v", attempt.Err())
			}

			return nil
		}

		if err := attempt.Err(); err != nil {
			t.Fatalf("retry inherited expired attempt: %v", err)
		}

		return nil
	}

	ops.wait = func(
		ctx context.Context,
		delay time.Duration,
	) error {
		operations = append(operations, "wait")

		if ctx.Err() != nil {
			t.Fatal("HTTP attempt expiration cancelled the overall budget")
		}

		if delay != guestGatewayReadinessInterval {
			t.Fatalf("unexpected retry interval: %v", delay)
		}

		return nil
	}

	err := waitForGuestGatewayWith(
		t.Context(),
		guestGatewayReadinessTimeout,
		ops,
	)
	if err != nil || attempts != 2 {
		t.Fatalf("HTTP retry: attempts=%d err=%v", attempts, err)
	}

	assertGuestGatewayReadinessSequence(
		t,
		operations,
		"service",
		"http",
		"wait",
		"service",
		"http",
	)
}

func TestGuestGatewayReadinessBudgetExpiryDuringObservation(
	t *testing.T,
) {
	ops := newGuestGatewayReadinessTestOperations(t)

	ops.observeService = func(
		ctx context.Context,
	) (guestServiceState, error) {
		<-ctx.Done()

		return guestServiceLifecycleActiveState(), nil
	}

	ops.probeHTTP = func(context.Context) error {
		t.Fatal("expired service observation reached HTTP readiness")

		return nil
	}

	err := waitForGuestGatewayWith(
		t.Context(),
		100*time.Millisecond,
		ops,
	)

	if !errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired observation: %v", err)
	}
}

func TestGuestGatewayReadinessBudgetExpiryDuringHTTP(t *testing.T) {
	ops := newGuestGatewayReadinessTestOperations(t)

	ops.probeHTTP = func(ctx context.Context) error {
		<-ctx.Done()

		return nil
	}

	err := waitForGuestGatewayWith(
		t.Context(),
		100*time.Millisecond,
		ops,
	)

	if !errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired HTTP readiness: %v", err)
	}
}
