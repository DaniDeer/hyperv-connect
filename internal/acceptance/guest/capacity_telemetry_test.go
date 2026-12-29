package guest

import (
	"context"
	"errors"
	"testing"
	"time"
)

// openGuestCapacityTelemetryTestHold reuses the qualified
// held-flow worker fixture and guarantees worker termination
// even when a telemetry regression fails.
func openGuestCapacityTelemetryTestHold(
	t *testing.T,
	ctx context.Context,
	fixture *guestRecoveryHoldTestFixture,
) *guestRecoveryHold {
	t.Helper()

	hold := fixture.open(t, ctx)

	t.Cleanup(func() {
		_ = hold.Close(ctx)

		waitGuestRecoveryHoldTestSignal(t, hold.Done())
	})

	return hold
}

func TestGuestCapacityTelemetryTimingContract(t *testing.T) {
	if guestCapacityTelemetryInterval != 12*time.Second {
		t.Fatal("unexpected capacity telemetry timing contract")
	}
}

func TestGuestCapacityTelemetryObserveValid(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	hold := openGuestCapacityTelemetryTestHold(
		t,
		t.Context(),
		fixture,
	)

	calls := 0

	err := observeGuestCapacityTelemetryWith(
		t.Context(),
		hold,
		func(
			ctx context.Context,
			done <-chan struct{},
			interval time.Duration,
		) error {
			calls++

			if ctx != t.Context() ||
				done != hold.Done() ||
				interval != guestCapacityTelemetryInterval {
				t.Fatal("capacity telemetry binding changed")
			}

			return nil
		},
	)

	if err != nil || calls != 1 {
		t.Fatalf("capacity telemetry failed: calls=%d err=%v", calls, err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 0)

	if hold.releaseRequested {
		t.Fatal("telemetry observation requested release")
	}

	if err := hold.Release(t.Context()); err != nil {
		t.Fatalf("subsequent coordinated release failed: %v", err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestCapacityTelemetryWaitFailure(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	hold := openGuestCapacityTelemetryTestHold(
		t,
		t.Context(),
		fixture,
	)

	failure := errors.New("telemetry observation failed")

	calls := 0

	err := observeGuestCapacityTelemetryWith(
		t.Context(),
		hold,
		func(
			context.Context,
			<-chan struct{},
			time.Duration,
		) error {
			calls++

			return failure
		},
	)

	if !errors.Is(err, errGuestCapacityTelemetry) ||
		!errors.Is(err, failure) ||
		calls != 1 {
		t.Fatalf("telemetry failure lost: calls=%d err=%v", calls, err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 0)

	if hold.releaseRequested {
		t.Fatal("failed observation released held resources")
	}

	if err := hold.Release(t.Context()); err != nil {
		t.Fatalf("caller resource ownership lost: %v", err)
	}
}

func TestGuestCapacityTelemetryCancelledBeforeStart(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	hold := openGuestCapacityTelemetryTestHold(
		t,
		t.Context(),
		fixture,
	)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	calls := 0

	err := observeGuestCapacityTelemetryWith(
		ctx,
		hold,
		func(
			context.Context,
			<-chan struct{},
			time.Duration,
		) error {
			calls++

			return nil
		},
	)

	if !errors.Is(err, errGuestCapacityTelemetry) ||
		!errors.Is(err, context.Canceled) ||
		calls != 0 {
		t.Fatalf("cancelled telemetry executed: calls=%d err=%v", calls, err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 0)

	if hold.releaseRequested {
		t.Fatal("cancelled telemetry requested release")
	}
}

func TestGuestCapacityTelemetryCancelledDuringWait(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	hold := openGuestCapacityTelemetryTestHold(
		t,
		t.Context(),
		fixture,
	)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	calls := 0

	err := observeGuestCapacityTelemetryWith(
		ctx,
		hold,
		func(
			context.Context,
			<-chan struct{},
			time.Duration,
		) error {
			calls++
			cancel()

			return nil
		},
	)

	if !errors.Is(err, errGuestCapacityTelemetry) ||
		!errors.Is(err, context.Canceled) ||
		calls != 1 {
		t.Fatalf("telemetry cancellation lost: calls=%d err=%v", calls, err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 0)

	if hold.releaseRequested {
		t.Fatal("cancelled observation requested release")
	}
}

func TestGuestCapacityTelemetryCombinedFailure(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	hold := openGuestCapacityTelemetryTestHold(
		t,
		t.Context(),
		fixture,
	)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	failure := errors.New("combined telemetry failure")

	err := observeGuestCapacityTelemetryWith(
		ctx,
		hold,
		func(
			context.Context,
			<-chan struct{},
			time.Duration,
		) error {
			cancel()

			return failure
		},
	)

	if !errors.Is(err, errGuestCapacityTelemetry) ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, failure) {
		t.Fatalf("combined telemetry failure lost: %v", err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 0)
}

func TestGuestCapacityTelemetryCompletedBeforeWait(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)
	fixture.immediate = true
	fixture.holdErr = errors.New("worker completed before telemetry")

	hold := openGuestCapacityTelemetryTestHold(
		t,
		t.Context(),
		fixture,
	)

	waitGuestRecoveryHoldTestSignal(t, hold.Done())

	calls := 0

	err := observeGuestCapacityTelemetryWith(
		t.Context(),
		hold,
		func(
			context.Context,
			<-chan struct{},
			time.Duration,
		) error {
			calls++

			return nil
		},
	)

	if !errors.Is(err, errGuestCapacityTelemetry) ||
		!errors.Is(err, errGuestCapacityTelemetryHoldCompleted) ||
		!errors.Is(err, fixture.holdErr) ||
		calls != 0 {
		t.Fatalf("completed worker accepted: calls=%d err=%v", calls, err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestCapacityTelemetryCompletedDuringWait(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)
	fixture.holdErr = errors.New("worker interrupted during telemetry")

	workerContext, cancel := context.WithCancel(t.Context())
	defer cancel()

	hold := openGuestCapacityTelemetryTestHold(
		t,
		workerContext,
		fixture,
	)

	calls := 0

	err := observeGuestCapacityTelemetryWith(
		t.Context(),
		hold,
		func(
			_ context.Context,
			done <-chan struct{},
			_ time.Duration,
		) error {
			calls++
			cancel()
			waitGuestRecoveryHoldTestSignal(t, done)

			return nil
		},
	)

	if !errors.Is(err, errGuestCapacityTelemetry) ||
		!errors.Is(err, errGuestCapacityTelemetryHoldCompleted) ||
		!errors.Is(err, fixture.holdErr) ||
		!errors.Is(err, context.Canceled) ||
		calls != 1 {
		t.Fatalf("completed worker accepted: calls=%d err=%v", calls, err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestCapacityTelemetryReleaseAlreadyRequested(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	hold := openGuestCapacityTelemetryTestHold(
		t,
		t.Context(),
		fixture,
	)

	// Represent a coordinator that already requested release.
	// Coordinator-owned state is not accessed by the worker.
	hold.releaseRequested = true

	calls := 0

	err := observeGuestCapacityTelemetryWith(
		t.Context(),
		hold,
		func(
			context.Context,
			<-chan struct{},
			time.Duration,
		) error {
			calls++

			return nil
		},
	)

	if !errors.Is(err, errGuestCapacityTelemetry) ||
		calls != 0 {
		t.Fatalf("releasing hold accepted: calls=%d err=%v", calls, err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 0)
}

func TestGuestCapacityTelemetryInvalidContract(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	hold := openGuestCapacityTelemetryTestHold(
		t,
		t.Context(),
		fixture,
	)

	calls := 0

	wait := func(
		context.Context,
		<-chan struct{},
		time.Duration,
	) error {
		calls++

		return nil
	}

	var missing context.Context

	tests := []struct {
		ctx  context.Context
		hold *guestRecoveryHold
		wait guestCapacityTelemetryWait
	}{
		{
			ctx:  missing,
			hold: hold,
			wait: wait,
		},
		{
			ctx:  t.Context(),
			hold: nil,
			wait: wait,
		},
		{
			ctx:  t.Context(),
			hold: &guestRecoveryHold{},
			wait: wait,
		},
		{
			ctx:  t.Context(),
			hold: hold,
		},
	}

	for _, test := range tests {
		err := observeGuestCapacityTelemetryWith(
			test.ctx,
			test.hold,
			test.wait,
		)

		if !errors.Is(err, errGuestCapacityTelemetry) {
			t.Fatalf("invalid telemetry contract accepted: %v", err)
		}
	}

	if calls != 0 {
		t.Fatalf("invalid telemetry invoked wait: %d", calls)
	}

	fixture.verifyCounts(t, 1, 1, 1, 0)
}

func TestGuestCapacityTelemetryNativeWaitElapsed(t *testing.T) {
	done := make(chan struct{})
	interval := 10 * time.Millisecond

	started := time.Now()

	err := waitGuestCapacityTelemetry(
		t.Context(),
		done,
		interval,
	)

	if err != nil {
		t.Fatalf("native elapsed wait failed: %v", err)
	}

	if elapsed := time.Since(started); elapsed < interval {
		t.Fatalf("native wait completed prematurely: %v", elapsed)
	}
}

func TestGuestCapacityTelemetryNativeWaitCompleted(t *testing.T) {
	done := make(chan struct{})
	close(done)

	err := waitGuestCapacityTelemetry(
		t.Context(),
		done,
		guestCapacityTelemetryInterval,
	)

	if !errors.Is(err, errGuestCapacityTelemetryHoldCompleted) {
		t.Fatalf("completed worker accepted by native wait: %v", err)
	}
}

func TestGuestCapacityTelemetryNativeWaitCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := waitGuestCapacityTelemetry(
		ctx,
		make(chan struct{}),
		guestCapacityTelemetryInterval,
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("native wait cancellation lost: %v", err)
	}
}

func TestGuestCapacityTelemetryNativeWaitDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	err := waitGuestCapacityTelemetry(
		ctx,
		make(chan struct{}),
		guestCapacityTelemetryInterval,
	)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("native wait deadline lost: %v", err)
	}
}

func TestGuestCapacityTelemetryNativeWaitInvalid(t *testing.T) {
	var missing context.Context

	done := make(chan struct{})

	tests := []struct {
		ctx      context.Context
		done     <-chan struct{}
		interval time.Duration
	}{
		{
			ctx:      missing,
			done:     done,
			interval: time.Second,
		},
		{
			ctx:      t.Context(),
			interval: time.Second,
		},
		{
			ctx:  t.Context(),
			done: done,
		},
		{
			ctx:      t.Context(),
			done:     done,
			interval: -time.Second,
		},
		{
			ctx:      t.Context(),
			done:     done,
			interval: guestCapacityTelemetryInterval + time.Second,
		},
	}

	for _, test := range tests {
		err := waitGuestCapacityTelemetry(
			test.ctx,
			test.done,
			test.interval,
		)

		if !errors.Is(err, errGuestCapacityTelemetry) {
			t.Fatalf("invalid native wait accepted: %v", err)
		}
	}
}

func TestGuestCapacityTelemetryNativeObserveCancelled(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	hold := openGuestCapacityTelemetryTestHold(
		t,
		t.Context(),
		fixture,
	)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := observeGuestCapacityTelemetry(ctx, hold)

	if !errors.Is(err, errGuestCapacityTelemetry) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("native telemetry cancellation lost: %v", err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 0)
}

func TestGuestCapacityTelemetryNativeInterval(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	hold := openGuestCapacityTelemetryTestHold(
		t,
		t.Context(),
		fixture,
	)

	ctx, cancel := context.WithTimeout(
		t.Context(),
		20*time.Second,
	)
	defer cancel()

	started := time.Now()

	if err := observeGuestCapacityTelemetry(ctx, hold); err != nil {
		t.Fatalf("native telemetry observation failed: %v", err)
	}

	elapsed := time.Since(started)

	if elapsed < guestCapacityTelemetryInterval {
		t.Fatalf("native telemetry interval incomplete: %v", elapsed)
	}

	fixture.verifyCounts(t, 1, 1, 1, 0)

	if hold.releaseRequested {
		t.Fatal("native telemetry observation requested release")
	}

	if err := hold.Release(ctx); err != nil {
		t.Fatalf("post-telemetry release failed: %v", err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 1)

	t.Logf("Complete capacity telemetry interval observed: %v", elapsed)
}
