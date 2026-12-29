package guest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

type guestGatewayRecoveryTestFixture struct {
	states         []guestGatewayRecoveryState
	operations     []string
	probeContexts  []context.Context
	probeDeadlines []time.Time
	waitContexts   []context.Context
	waitDelays     []time.Duration
	probeFailure   error
	waitFailure    error
	cancelProbe    context.CancelFunc
	cancelWait     context.CancelFunc
}

func (fixture *guestGatewayRecoveryTestFixture) probe(
	ctx context.Context,
) (guestGatewayRecoveryState, error) {
	index := len(fixture.probeContexts)

	fixture.operations = append(fixture.operations, "probe")
	fixture.probeContexts = append(fixture.probeContexts, ctx)

	if deadline, ok := ctx.Deadline(); ok {
		fixture.probeDeadlines = append(
			fixture.probeDeadlines,
			deadline,
		)
	}

	if fixture.cancelProbe != nil {
		fixture.cancelProbe()
	}

	if fixture.probeFailure != nil {
		return 0, fixture.probeFailure
	}

	if index >= len(fixture.states) {
		return 0, errors.New("unexpected additional probe")
	}

	return fixture.states[index], nil
}

func (fixture *guestGatewayRecoveryTestFixture) wait(
	ctx context.Context,
	delay time.Duration,
) error {
	fixture.operations = append(fixture.operations, "wait")
	fixture.waitContexts = append(fixture.waitContexts, ctx)
	fixture.waitDelays = append(fixture.waitDelays, delay)

	if fixture.cancelWait != nil {
		fixture.cancelWait()
	}

	return fixture.waitFailure
}

func newGuestGatewayRecoveryTestContext(
	t *testing.T,
) (context.Context, context.CancelFunc) {
	t.Helper()

	return context.WithTimeout(t.Context(), 10*time.Second)
}

func verifyGuestGatewayRecoveryOperations(
	t *testing.T,
	fixture *guestGatewayRecoveryTestFixture,
	expected ...string,
) {
	t.Helper()

	if !reflect.DeepEqual(fixture.operations, expected) {
		t.Fatalf("operations: got %v, want %v",
			fixture.operations, expected)
	}
}

func TestGuestGatewayRecoveryObservationTimingContract(t *testing.T) {
	if guestGatewayRecoveryProbeTimeout != 2*time.Second ||
		guestGatewayRecoveryRetryDelay != time.Second {
		t.Fatal("unexpected gateway recovery timing contract")
	}
}

func TestGuestGatewayRecoveryObservationImmediateInterruption(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	defer cancel()

	fixture := guestGatewayRecoveryTestFixture{
		states: []guestGatewayRecoveryState{
			guestGatewayRecoveryUnavailable,
		},
	}

	if err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryUnavailable,
		fixture.probe,
		fixture.wait,
	); err != nil {
		t.Fatal(err)
	}

	verifyGuestGatewayRecoveryOperations(t, &fixture, "probe")
}

func TestGuestGatewayRecoveryObservationImmediateRestoration(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	defer cancel()

	fixture := guestGatewayRecoveryTestFixture{
		states: []guestGatewayRecoveryState{
			guestGatewayRecoveryReachable,
		},
	}

	if err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryReachable,
		fixture.probe,
		fixture.wait,
	); err != nil {
		t.Fatal(err)
	}

	verifyGuestGatewayRecoveryOperations(t, &fixture, "probe")
}

func TestGuestGatewayRecoveryObservationRetryInterruption(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	defer cancel()

	fixture := guestGatewayRecoveryTestFixture{
		states: []guestGatewayRecoveryState{
			guestGatewayRecoveryReachable,
			guestGatewayRecoveryReachable,
			guestGatewayRecoveryUnavailable,
		},
	}

	if err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryUnavailable,
		fixture.probe,
		fixture.wait,
	); err != nil {
		t.Fatal(err)
	}

	verifyGuestGatewayRecoveryOperations(
		t,
		&fixture,
		"probe", "wait", "probe", "wait", "probe",
	)

	expected := []time.Duration{time.Second, time.Second}

	if !reflect.DeepEqual(fixture.waitDelays, expected) {
		t.Fatalf("retry delays: got %v, want %v",
			fixture.waitDelays, expected)
	}
}

func TestGuestGatewayRecoveryObservationRetryRestoration(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	defer cancel()

	fixture := guestGatewayRecoveryTestFixture{
		states: []guestGatewayRecoveryState{
			guestGatewayRecoveryUnavailable,
			guestGatewayRecoveryUnavailable,
			guestGatewayRecoveryReachable,
		},
	}

	if err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryReachable,
		fixture.probe,
		fixture.wait,
	); err != nil {
		t.Fatal(err)
	}

	verifyGuestGatewayRecoveryOperations(
		t,
		&fixture,
		"probe", "wait", "probe", "wait", "probe",
	)
}

func TestGuestGatewayRecoveryObservationInvalidObservation(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	defer cancel()

	fixture := guestGatewayRecoveryTestFixture{
		states: []guestGatewayRecoveryState{0},
	}

	err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryUnavailable,
		fixture.probe,
		fixture.wait,
	)

	if !errors.Is(err, errGuestGatewayRecoveryObservation) {
		t.Fatalf("invalid observation accepted: %v", err)
	}

	verifyGuestGatewayRecoveryOperations(t, &fixture, "probe")
}

func TestGuestGatewayRecoveryObservationProbeFailure(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	defer cancel()

	failure := errors.New("gateway observation adapter failed")

	fixture := guestGatewayRecoveryTestFixture{
		probeFailure: failure,
	}

	err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryUnavailable,
		fixture.probe,
		fixture.wait,
	)

	if !errors.Is(err, errGuestGatewayRecoveryObservation) ||
		!errors.Is(err, failure) {
		t.Fatalf("probe failure: %v", err)
	}

	verifyGuestGatewayRecoveryOperations(t, &fixture, "probe")
}

func TestGuestGatewayRecoveryObservationWaitFailure(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	defer cancel()

	failure := errors.New("gateway retry wait failed")

	fixture := guestGatewayRecoveryTestFixture{
		states: []guestGatewayRecoveryState{
			guestGatewayRecoveryReachable,
		},
		waitFailure: failure,
	}

	err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryUnavailable,
		fixture.probe,
		fixture.wait,
	)

	if !errors.Is(err, errGuestGatewayRecoveryObservation) ||
		!errors.Is(err, failure) {
		t.Fatalf("wait failure: %v", err)
	}

	verifyGuestGatewayRecoveryOperations(t, &fixture, "probe", "wait")
}

func TestGuestGatewayRecoveryObservationCancelledBeforeStart(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	cancel()

	fixture := guestGatewayRecoveryTestFixture{}

	err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryUnavailable,
		fixture.probe,
		fixture.wait,
	)

	if !errors.Is(err, errGuestGatewayRecoveryObservation) ||
		!errors.Is(err, context.Canceled) ||
		len(fixture.operations) != 0 {
		t.Fatalf("cancelled observation: err=%v operations=%v",
			err, fixture.operations)
	}
}

func TestGuestGatewayRecoveryObservationCancelledDuringProbe(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	defer cancel()

	fixture := guestGatewayRecoveryTestFixture{
		states: []guestGatewayRecoveryState{
			guestGatewayRecoveryUnavailable,
		},
		cancelProbe: cancel,
	}

	err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryUnavailable,
		fixture.probe,
		fixture.wait,
	)

	if !errors.Is(err, errGuestGatewayRecoveryObservation) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled probe was accepted: %v", err)
	}

	verifyGuestGatewayRecoveryOperations(t, &fixture, "probe")
}

func TestGuestGatewayRecoveryObservationCancelledDuringWait(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	defer cancel()

	fixture := guestGatewayRecoveryTestFixture{
		states: []guestGatewayRecoveryState{
			guestGatewayRecoveryUnavailable,
			guestGatewayRecoveryReachable,
		},
		cancelWait: cancel,
	}

	err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryReachable,
		fixture.probe,
		fixture.wait,
	)

	if !errors.Is(err, errGuestGatewayRecoveryObservation) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled retry was accepted: %v", err)
	}

	verifyGuestGatewayRecoveryOperations(t, &fixture, "probe", "wait")
}

func TestGuestGatewayRecoveryObservationCombinedFailure(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	defer cancel()

	failure := errors.New("gateway probe operation failed")

	fixture := guestGatewayRecoveryTestFixture{
		probeFailure: failure,
		cancelProbe:  cancel,
	}

	err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryUnavailable,
		fixture.probe,
		fixture.wait,
	)

	if !errors.Is(err, errGuestGatewayRecoveryObservation) ||
		!errors.Is(err, failure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("combined probe failure: %v", err)
	}

	verifyGuestGatewayRecoveryOperations(t, &fixture, "probe")
}

func TestGuestGatewayRecoveryObservationExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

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
		t.Fatalf("expired observation: err=%v operations=%v",
			err, fixture.operations)
	}
}

func TestGuestGatewayRecoveryObservationEarlierParentDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		time.Second,
	)
	defer cancel()

	fixture := guestGatewayRecoveryTestFixture{
		states: []guestGatewayRecoveryState{
			guestGatewayRecoveryReachable,
			guestGatewayRecoveryUnavailable,
		},
	}

	if err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryUnavailable,
		fixture.probe,
		fixture.wait,
	); err != nil {
		t.Fatal(err)
	}

	parentDeadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("parent has no deadline")
	}

	if len(fixture.probeDeadlines) != 2 {
		t.Fatalf("unexpected probe deadlines: %v",
			fixture.probeDeadlines)
	}

	for _, deadline := range fixture.probeDeadlines {
		if !deadline.Equal(parentDeadline) {
			t.Fatalf("probe extended parent deadline: got %v, want %v",
				deadline, parentDeadline)
		}
	}

	if len(fixture.waitContexts) != 1 ||
		fixture.waitContexts[0] != ctx {
		t.Fatal("retry wait did not retain the observation context")
	}

	if ctx.Err() != nil {
		t.Fatalf("observation cancelled its caller: %v", ctx.Err())
	}
}

func TestGuestGatewayRecoveryObservationIndependentProbeBudgets(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	defer cancel()

	fixture := guestGatewayRecoveryTestFixture{
		states: []guestGatewayRecoveryState{
			guestGatewayRecoveryUnavailable,
			guestGatewayRecoveryReachable,
		},
	}

	var budgets []time.Duration

	probe := func(execution context.Context) (
		guestGatewayRecoveryState,
		error,
	) {
		deadline, ok := execution.Deadline()
		if !ok {
			t.Fatal("probe received no deadline")
		}

		budgets = append(budgets, time.Until(deadline))

		return fixture.probe(execution)
	}

	if err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryReachable,
		probe,
		fixture.wait,
	); err != nil {
		t.Fatal(err)
	}

	if len(budgets) != 2 ||
		len(fixture.probeContexts) != 2 {
		t.Fatal("expected exactly two bounded attempts")
	}

	for _, budget := range budgets {
		if budget <= time.Second ||
			budget > 2*time.Second {
			t.Fatalf("unexpected probe budget: %v", budget)
		}
	}

	if fixture.probeContexts[0] == fixture.probeContexts[1] {
		t.Fatal("probe attempts reused the same execution context")
	}

	for _, execution := range fixture.probeContexts {
		if !errors.Is(execution.Err(), context.Canceled) {
			t.Fatalf("probe context was not released: %v",
				execution.Err())
		}
	}

	if ctx.Err() != nil {
		t.Fatalf("observation cancelled its caller: %v", ctx.Err())
	}
}

func TestGuestGatewayRecoveryObservationInvalidDependencies(t *testing.T) {
	ctx, cancel := newGuestGatewayRecoveryTestContext(t)
	defer cancel()

	fixture := guestGatewayRecoveryTestFixture{}

	tests := []struct {
		name     string
		expected guestGatewayRecoveryState
		probe    guestGatewayRecoveryProbe
		wait     guestGatewayRecoveryWait
	}{
		{
			name:  "invalid-state",
			probe: fixture.probe,
			wait:  fixture.wait,
		},
		{
			name:     "missing-probe",
			expected: guestGatewayRecoveryReachable,
			wait:     fixture.wait,
		},
		{
			name:     "missing-wait",
			expected: guestGatewayRecoveryUnavailable,
			probe:    fixture.probe,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := waitForGuestGatewayRecoveryWith(
				ctx,
				test.expected,
				test.probe,
				test.wait,
			)

			if !errors.Is(
				err,
				errInvalidGuestGatewayRecoveryObservation,
			) || len(fixture.operations) != 0 {
				t.Fatalf("invalid contract: err=%v operations=%v",
					err, fixture.operations)
			}
		})
	}
}

func TestGuestGatewayRecoveryObservationMissingDeadline(t *testing.T) {
	ctx := context.WithoutCancel(t.Context())

	fixture := guestGatewayRecoveryTestFixture{}

	err := waitForGuestGatewayRecoveryWith(
		ctx,
		guestGatewayRecoveryReachable,
		fixture.probe,
		fixture.wait,
	)

	if !errors.Is(
		err,
		errInvalidGuestGatewayRecoveryObservation,
	) || len(fixture.operations) != 0 {
		t.Fatalf("unbounded observation: err=%v operations=%v",
			err, fixture.operations)
	}
}

func TestGuestGatewayRecoveryObservationMissingContext(t *testing.T) {
	var missing context.Context

	fixture := guestGatewayRecoveryTestFixture{}

	err := waitForGuestGatewayRecoveryWith(
		missing,
		guestGatewayRecoveryReachable,
		fixture.probe,
		fixture.wait,
	)

	if !errors.Is(
		err,
		errInvalidGuestGatewayRecoveryObservation,
	) || len(fixture.operations) != 0 {
		t.Fatalf("missing context: err=%v operations=%v",
			err, fixture.operations)
	}
}
