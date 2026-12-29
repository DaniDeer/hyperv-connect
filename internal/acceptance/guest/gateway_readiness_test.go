package guest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func newGuestGatewayReadinessTestOperations(
	t *testing.T,
) guestGatewayReadinessOperations {
	t.Helper()

	return guestGatewayReadinessOperations{
		observeService: func(
			context.Context,
		) (guestServiceState, error) {
			return guestServiceLifecycleActiveState(), nil
		},
		probeHTTP: func(context.Context) error {
			return nil
		},
		wait: func(context.Context, time.Duration) error {
			t.Fatal("unexpected gateway readiness retry")

			return nil
		},
	}
}

func assertGuestGatewayReadinessSequence(
	t *testing.T,
	actual []string,
	expected ...string,
) {
	t.Helper()

	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf(
			"readiness sequence: actual=%v expected=%v",
			actual, expected,
		)
	}
}

func TestGuestGatewayReadinessTimingContract(t *testing.T) {
	if guestGatewayReadinessTimeout != 120*time.Second ||
		guestGatewayReadinessHTTPTimeout != 2*time.Second ||
		guestGatewayReadinessInterval != time.Second {
		t.Fatal("unexpected gateway readiness timing contract")
	}
}

func TestGuestGatewayReadinessImmediate(t *testing.T) {
	var operations []string

	ops := newGuestGatewayReadinessTestOperations(t)

	ops.observeService = func(
		ctx context.Context,
	) (guestServiceState, error) {
		operations = append(operations, "service")

		deadline, ok := ctx.Deadline()
		if !ok {
			t.Fatal("service observation has no bounded context")
		}

		remaining := time.Until(deadline)

		if remaining <= 0 ||
			remaining > guestGatewayReadinessTimeout {
			t.Fatalf("invalid readiness deadline: %v", remaining)
		}

		return guestServiceLifecycleActiveState(), nil
	}

	ops.probeHTTP = func(ctx context.Context) error {
		operations = append(operations, "http")

		deadline, ok := ctx.Deadline()
		if !ok {
			t.Fatal("HTTP readiness probe has no deadline")
		}

		remaining := time.Until(deadline)

		if remaining <= 0 ||
			remaining > guestGatewayReadinessHTTPTimeout {
			t.Fatalf("invalid HTTP readiness deadline: %v", remaining)
		}

		return nil
	}

	err := waitForGuestGatewayWith(
		t.Context(),
		guestGatewayReadinessTimeout,
		ops,
	)
	if err != nil {
		t.Fatal(err)
	}

	assertGuestGatewayReadinessSequence(
		t, operations, "service", "http",
	)
}

func TestGuestGatewayReadinessInactiveThenReady(t *testing.T) {
	var operations []string
	observations := 0

	ops := newGuestGatewayReadinessTestOperations(t)

	ops.observeService = func(
		context.Context,
	) (guestServiceState, error) {
		operations = append(operations, "service")

		observations++

		if observations == 1 {
			return guestServiceLifecycleCleanState(), nil
		}

		return guestServiceLifecycleActiveState(), nil
	}

	ops.probeHTTP = func(context.Context) error {
		operations = append(operations, "http")

		return nil
	}

	ops.wait = func(
		_ context.Context,
		delay time.Duration,
	) error {
		operations = append(operations, "wait")

		if delay != time.Second {
			t.Fatalf("unexpected retry interval: %v", delay)
		}

		return nil
	}

	err := waitForGuestGatewayWith(
		t.Context(),
		guestGatewayReadinessTimeout,
		ops,
	)
	if err != nil {
		t.Fatal(err)
	}

	assertGuestGatewayReadinessSequence(
		t,
		operations,
		"service",
		"wait",
		"service",
		"http",
	)
}

func TestGuestGatewayReadinessHTTPRetry(t *testing.T) {
	failure := errors.New("injected gateway HTTP failure")

	var operations []string
	attempts := 0

	ops := newGuestGatewayReadinessTestOperations(t)

	ops.observeService = func(
		context.Context,
	) (guestServiceState, error) {
		operations = append(operations, "service")

		return guestServiceLifecycleActiveState(), nil
	}

	ops.probeHTTP = func(context.Context) error {
		operations = append(operations, "http")

		attempts++

		if attempts == 1 {
			return failure
		}

		return nil
	}

	ops.wait = func(
		_ context.Context,
		delay time.Duration,
	) error {
		operations = append(operations, "wait")

		if delay != time.Second {
			t.Fatalf("unexpected retry interval: %v", delay)
		}

		return nil
	}

	err := waitForGuestGatewayWith(
		t.Context(),
		guestGatewayReadinessTimeout,
		ops,
	)
	if err != nil {
		t.Fatal(err)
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

func TestGuestGatewayReadinessNonReadyStates(t *testing.T) {
	unloaded := guestServiceLifecycleActiveState()
	unloaded.loadState = "not-found"

	activating := guestServiceLifecycleActiveState()
	activating.activeState = "activating"

	notRunning := guestServiceLifecycleActiveState()
	notRunning.subState = "exited"

	unsuccessful := guestServiceLifecycleActiveState()
	unsuccessful.result = "exit-code"

	tests := []struct {
		name  string
		state guestServiceState
	}{
		{name: "unloaded", state: unloaded},
		{name: "activating", state: activating},
		{name: "not running", state: notRunning},
		{name: "unsuccessful", state: unsuccessful},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			observations := 0
			probes := 0
			waits := 0

			ops := newGuestGatewayReadinessTestOperations(t)

			ops.observeService = func(
				context.Context,
			) (guestServiceState, error) {
				observations++

				if observations == 1 {
					return test.state, nil
				}

				return guestServiceLifecycleActiveState(), nil
			}

			ops.probeHTTP = func(context.Context) error {
				probes++

				if observations != 2 {
					t.Fatal("HTTP readiness probe reached a nonready service")
				}

				return nil
			}

			ops.wait = func(
				context.Context,
				time.Duration,
			) error {
				waits++

				return nil
			}

			err := waitForGuestGatewayWith(
				t.Context(),
				guestGatewayReadinessTimeout,
				ops,
			)

			if err != nil ||
				observations != 2 ||
				probes != 1 ||
				waits != 1 {
				t.Fatalf(
					"nonready state: observations=%d probes=%d waits=%d err=%v",
					observations, probes, waits, err,
				)
			}
		})
	}
}

func TestGuestGatewayReadinessObservationFailure(t *testing.T) {
	failure := errors.New("injected service observation failure")
	observations := 0

	ops := newGuestGatewayReadinessTestOperations(t)

	ops.observeService = func(
		context.Context,
	) (guestServiceState, error) {
		observations++

		return guestServiceLifecycleActiveState(), failure
	}

	ops.probeHTTP = func(context.Context) error {
		t.Fatal("failed service observation reached HTTP readiness")

		return nil
	}

	err := waitForGuestGatewayWith(
		t.Context(),
		guestGatewayReadinessTimeout,
		ops,
	)

	if observations != 1 ||
		!errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, failure) {
		t.Fatalf("observation failure: observations=%d err=%v", observations, err)
	}
}

func TestGuestGatewayReadinessWaitFailure(t *testing.T) {
	failure := errors.New("injected readiness wait failure")
	waits := 0

	ops := newGuestGatewayReadinessTestOperations(t)

	ops.observeService = func(
		context.Context,
	) (guestServiceState, error) {
		return guestServiceLifecycleCleanState(), nil
	}

	ops.probeHTTP = func(context.Context) error {
		t.Fatal("inactive service reached HTTP readiness")

		return nil
	}

	ops.wait = func(
		context.Context,
		time.Duration,
	) error {
		waits++

		return failure
	}

	err := waitForGuestGatewayWith(
		t.Context(),
		guestGatewayReadinessTimeout,
		ops,
	)

	if waits != 1 ||
		!errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, failure) {
		t.Fatalf("wait failure: waits=%d err=%v", waits, err)
	}
}

func TestGuestGatewayReadinessCancelledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	ops := newGuestGatewayReadinessTestOperations(t)

	ops.observeService = func(
		context.Context,
	) (guestServiceState, error) {
		t.Fatal("cancelled readiness reached service observation")

		return guestServiceState{}, nil
	}

	err := waitForGuestGatewayWith(
		ctx,
		guestGatewayReadinessTimeout,
		ops,
	)

	if !errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled readiness: %v", err)
	}
}

func TestGuestGatewayReadinessCancelledDuringObservation(
	t *testing.T,
) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	ops := newGuestGatewayReadinessTestOperations(t)

	ops.observeService = func(
		context.Context,
	) (guestServiceState, error) {
		cancel()

		return guestServiceLifecycleActiveState(), nil
	}

	ops.probeHTTP = func(context.Context) error {
		t.Fatal("cancelled service observation reached HTTP readiness")

		return nil
	}

	err := waitForGuestGatewayWith(
		ctx,
		guestGatewayReadinessTimeout,
		ops,
	)

	if !errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled observation: %v", err)
	}
}

func TestGuestGatewayReadinessCancelledDuringHTTP(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	ops := newGuestGatewayReadinessTestOperations(t)

	ops.probeHTTP = func(context.Context) error {
		cancel()

		return nil
	}

	err := waitForGuestGatewayWith(
		ctx,
		guestGatewayReadinessTimeout,
		ops,
	)

	if !errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled HTTP readiness: %v", err)
	}
}

func TestGuestGatewayReadinessTimeout(t *testing.T) {
	failure := errors.New("gateway response unavailable")

	ops := newGuestGatewayReadinessTestOperations(t)

	ops.probeHTTP = func(context.Context) error {
		return failure
	}

	ops.wait = func(
		ctx context.Context,
		_ time.Duration,
	) error {
		<-ctx.Done()

		return ctx.Err()
	}

	err := waitForGuestGatewayWith(
		t.Context(),
		100*time.Millisecond,
		ops,
	)

	if !errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, context.DeadlineExceeded) ||
		!errors.Is(err, failure) {
		t.Fatalf("readiness timeout: %v", err)
	}
}

func TestGuestGatewayReadinessEarlierParentDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	ops := newGuestGatewayReadinessTestOperations(t)

	ops.observeService = func(
		context.Context,
	) (guestServiceState, error) {
		t.Fatal("expired parent reached service observation")

		return guestServiceState{}, nil
	}

	err := waitForGuestGatewayWith(
		ctx,
		guestGatewayReadinessTimeout,
		ops,
	)

	if !errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired parent deadline: %v", err)
	}
}

func TestGuestGatewayReadinessInvalidDependencies(t *testing.T) {
	var missing context.Context

	ops := guestGatewayReadinessOperations{
		observeService: func(
			context.Context,
		) (guestServiceState, error) {
			t.Fatal("invalid configuration reached service observation")

			return guestServiceState{}, nil
		},
		probeHTTP: func(context.Context) error {
			t.Fatal("invalid configuration reached HTTP readiness")

			return nil
		},
		wait: func(context.Context, time.Duration) error {
			t.Fatal("invalid configuration reached retry scheduling")

			return nil
		},
	}

	missingObservation := ops
	missingObservation.observeService = nil

	missingHTTP := ops
	missingHTTP.probeHTTP = nil

	missingWait := ops
	missingWait.wait = nil

	tests := []struct {
		ctx     context.Context
		timeout time.Duration
		ops     guestGatewayReadinessOperations
	}{
		{
			ctx:     missing,
			timeout: guestGatewayReadinessTimeout,
			ops:     ops,
		},
		{
			ctx: t.Context(),
			ops: ops,
		},
		{
			ctx:     t.Context(),
			timeout: -time.Second,
			ops:     ops,
		},
		{
			ctx:     t.Context(),
			timeout: guestGatewayReadinessTimeout + time.Second,
			ops:     ops,
		},
		{
			ctx:     t.Context(),
			timeout: guestGatewayReadinessTimeout,
			ops:     missingObservation,
		},
		{
			ctx:     t.Context(),
			timeout: guestGatewayReadinessTimeout,
			ops:     missingHTTP,
		},
		{
			ctx:     t.Context(),
			timeout: guestGatewayReadinessTimeout,
			ops:     missingWait,
		},
	}

	for _, test := range tests {
		err := waitForGuestGatewayWith(
			test.ctx,
			test.timeout,
			test.ops,
		)

		if !errors.Is(err, errGuestGatewayReadiness) {
			t.Fatalf("invalid readiness dependencies: %v", err)
		}
	}
}
