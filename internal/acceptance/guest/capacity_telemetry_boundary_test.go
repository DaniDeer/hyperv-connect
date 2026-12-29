package guest

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestGuestCapacityTelemetryExpiredDeadline(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	hold := openGuestCapacityTelemetryTestHold(
		t,
		t.Context(),
		fixture,
	)

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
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

			return nil
		},
	)

	if !errors.Is(err, errGuestCapacityTelemetry) ||
		!errors.Is(err, context.DeadlineExceeded) ||
		calls != 0 {
		t.Fatalf(
			"expired telemetry executed: calls=%d err=%v",
			calls,
			err,
		)
	}

	fixture.verifyCounts(t, 1, 1, 1, 0)
}

func TestGuestCapacityTelemetryNativeWaitLiveDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		20*time.Millisecond,
	)
	defer cancel()

	err := waitGuestCapacityTelemetry(
		ctx,
		make(chan struct{}),
		guestCapacityTelemetryInterval,
	)

	if !errors.Is(err, errGuestCapacityTelemetry) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("live telemetry deadline lost: %v", err)
	}
}

func TestGuestCapacityTelemetryNativeWaitLiveCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	timer := time.AfterFunc(
		10*time.Millisecond,
		cancel,
	)
	defer timer.Stop()

	err := waitGuestCapacityTelemetry(
		ctx,
		make(chan struct{}),
		guestCapacityTelemetryInterval,
	)

	if !errors.Is(err, errGuestCapacityTelemetry) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("live telemetry cancellation lost: %v", err)
	}
}

func TestGuestCapacityTelemetryNativeWaitLiveCompletion(t *testing.T) {
	done := make(chan struct{})

	timer := time.AfterFunc(
		10*time.Millisecond,
		func() {
			close(done)
		},
	)
	defer timer.Stop()

	err := waitGuestCapacityTelemetry(
		t.Context(),
		done,
		guestCapacityTelemetryInterval,
	)

	if !errors.Is(err, errGuestCapacityTelemetry) ||
		!errors.Is(err, errGuestCapacityTelemetryHoldCompleted) {
		t.Fatalf("live worker completion lost: %v", err)
	}
}

func TestGuestCapacityTelemetryCombinedObservationCompletionFailure(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)
	fixture.holdErr = errors.New("held flow observation failed")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	hold := openGuestCapacityTelemetryTestHold(
		t,
		ctx,
		fixture,
	)

	failure := errors.New("telemetry wait failed")

	err := observeGuestCapacityTelemetryWith(
		ctx,
		hold,
		func(
			_ context.Context,
			done <-chan struct{},
			_ time.Duration,
		) error {
			cancel()
			waitGuestRecoveryHoldTestSignal(t, done)

			return failure
		},
	)

	if !errors.Is(err, errGuestCapacityTelemetry) ||
		!errors.Is(err, errGuestCapacityTelemetryHoldCompleted) ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, failure) ||
		!errors.Is(err, fixture.holdErr) {
		t.Fatalf("combined telemetry completion failure lost: %v", err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestCapacityTelemetryPreviouslyReleasedHold(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	hold := openGuestCapacityTelemetryTestHold(
		t,
		t.Context(),
		fixture,
	)

	if err := hold.Release(t.Context()); err != nil {
		t.Fatalf("fixture release failed: %v", err)
	}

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
		calls != 0 {
		t.Fatalf(
			"previously released hold accepted: calls=%d err=%v",
			calls,
			err,
		)
	}

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestCapacityTelemetryNativeInvalidHandle(t *testing.T) {
	for _, hold := range []*guestRecoveryHold{
		nil,
		{},
	} {
		if err := observeGuestCapacityTelemetry(
			t.Context(),
			hold,
		); !errors.Is(err, errGuestCapacityTelemetry) {
			t.Fatalf("invalid native telemetry hold accepted: %v", err)
		}
	}
}

// guestCapacityTelemetryDeadlineContext models the interval
// between an effective deadline and cancellation notification.
type guestCapacityTelemetryDeadlineContext struct {
	context.Context
	deadline time.Time
}

func (ctx guestCapacityTelemetryDeadlineContext) Deadline() (time.Time, bool) {
	return ctx.deadline, true
}

func TestGuestCapacityTelemetryDeadlineNotificationBoundary(t *testing.T) {
	ctx := guestCapacityTelemetryDeadlineContext{
		Context:  t.Context(),
		deadline: time.Now().Add(-time.Second),
	}

	if ctx.Err() != nil {
		t.Fatalf("invalid delayed notification fixture: %v", ctx.Err())
	}

	err := waitGuestCapacityTelemetry(
		ctx,
		make(chan struct{}),
		guestCapacityTelemetryInterval,
	)

	if !errors.Is(err, errGuestCapacityTelemetry) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("elapsed effective deadline accepted: %v", err)
	}
}
