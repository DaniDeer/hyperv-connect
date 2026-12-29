package guest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func receiveGuestRecoveryHoldTestResult(
	t *testing.T,
	result <-chan error,
) error {
	t.Helper()

	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()

	select {
	case err := <-result:
		return err

	case <-timer.C:
		t.Fatal("recovery hold test result timed out")

		return errGuestRecoveryHold
	}
}

func TestGuestRecoveryHoldReleaseWaitsForClosure(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	closing := make(chan struct{})
	allowClose := make(chan struct{})

	defer func() {
		select {
		case <-allowClose:
		default:
			close(allowClose)
		}
	}()

	acquire := fixture.acquire(t, t.Context())

	hold, err := openGuestRecoveryHoldWith(
		t.Context(),
		fixture.settings,
		func(
			ctx context.Context,
			settings networkprobe.ExternalProbeSettings,
		) (guestRecoveryHeldFlow, error) {
			flow, err := acquire(ctx, settings)
			closeFlow := flow.closeFlow

			flow.closeFlow = func() error {
				close(closing)
				<-allowClose

				return closeFlow()
			}

			return flow, err
		},
	)

	if err != nil || hold == nil {
		t.Fatalf("recovery hold acquisition failed: %v", err)
	}

	waitGuestRecoveryHoldTestSignal(t, fixture.started)

	result := make(chan error, 1)
	execution := t.Context()

	go func() {
		result <- hold.Release(execution)
	}()

	waitGuestRecoveryHoldTestSignal(t, closing)

	select {
	case err := <-result:
		t.Fatalf("release returned before socket closure: %v", err)

	default:
	}

	select {
	case <-hold.Done():
		t.Fatal("completion published before socket closure")

	default:
	}

	fixture.verifyCounts(t, 1, 1, 1, 0)

	close(allowClose)

	if err := receiveGuestRecoveryHoldTestResult(t, result); err != nil {
		t.Fatalf("release acknowledgement failed: %v", err)
	}

	waitGuestRecoveryHoldTestSignal(t, hold.Done())

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestRecoveryHoldCancelledReleaseBeforeSignal(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)
	hold := fixture.open(t, t.Context())

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := hold.Release(ctx)

	if !errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled release result lost: %v", err)
	}

	select {
	case <-hold.release:
		t.Fatal("cancelled coordinator signalled release")

	default:
	}

	fixture.verifyCounts(t, 1, 1, 1, 0)

	err = hold.Close(t.Context())

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cleanup after cancelled release failed: %v", err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestRecoveryHoldCancelledReleaseWait(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	releaseSeen := make(chan struct{})
	acquire := fixture.acquire(t, t.Context())

	hold, err := openGuestRecoveryHoldWith(
		t.Context(),
		fixture.settings,
		func(
			ctx context.Context,
			settings networkprobe.ExternalProbeSettings,
		) (guestRecoveryHeldFlow, error) {
			flow, err := acquire(ctx, settings)

			flow.holdForRecovery = func(
				execution context.Context,
				release <-chan struct{},
			) error {
				fixture.holds.Add(1)
				close(fixture.started)

				select {
				case <-release:
					close(releaseSeen)

				case <-execution.Done():
					return execution.Err()
				}

				<-execution.Done()

				return execution.Err()
			}

			return flow, err
		},
	)

	if err != nil || hold == nil {
		t.Fatalf("recovery hold acquisition failed: %v", err)
	}

	waitGuestRecoveryHoldTestSignal(t, fixture.started)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	result := make(chan error, 1)

	go func() {
		result <- hold.Release(ctx)
	}()

	waitGuestRecoveryHoldTestSignal(t, releaseSeen)
	cancel()

	err = receiveGuestRecoveryHoldTestResult(t, result)

	if !errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled release wait lost: %v", err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 0)

	err = hold.Close(t.Context())

	if !errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("worker cleanup failed: %v", err)
	}

	waitGuestRecoveryHoldTestSignal(t, hold.Done())

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestRecoveryHoldCloseOnlyFailure(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)
	fixture.closeErr = errors.New("socket closure failed")

	hold := fixture.open(t, t.Context())

	err := hold.Release(t.Context())

	if !errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, fixture.closeErr) {
		t.Fatalf("socket closure failure lost: %v", err)
	}

	waitGuestRecoveryHoldTestSignal(t, hold.Done())

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestRecoveryHoldCancelledAfterCounters(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	acquire := fixture.acquire(t, ctx)

	hold, err := openGuestRecoveryHoldWith(
		ctx,
		fixture.settings,
		func(
			execution context.Context,
			settings networkprobe.ExternalProbeSettings,
		) (guestRecoveryHeldFlow, error) {
			flow, err := acquire(execution, settings)
			counters := flow.counters

			flow.counters = func() receipt.Counters {
				observed := counters()
				cancel()

				return observed
			}

			return flow, err
		},
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf(
			"cancelled counter observation transferred: hold=%v err=%v",
			hold,
			err,
		)
	}

	fixture.verifyCounts(t, 1, 1, 0, 1)
}

func TestGuestRecoveryHoldCombinedAcquisitionCancellation(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	fixture.acquireErr = errors.New("acquisition failed")
	fixture.closeErr = errors.New("acquisition cleanup failed")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	acquire := fixture.acquire(t, ctx)

	hold, err := openGuestRecoveryHoldWith(
		ctx,
		fixture.settings,
		func(
			execution context.Context,
			settings networkprobe.ExternalProbeSettings,
		) (guestRecoveryHeldFlow, error) {
			flow, err := acquire(execution, settings)
			cancel()

			return flow, err
		},
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, fixture.acquireErr) ||
		!errors.Is(err, fixture.closeErr) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf(
			"combined acquisition failure lost: hold=%v err=%v",
			hold,
			err,
		)
	}

	fixture.verifyCounts(t, 1, 0, 0, 1)
}

func TestGuestRecoveryHoldCancelledCleanupFailure(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)
	fixture.closeErr = errors.New("cancelled worker closure failed")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	hold := fixture.open(t, ctx)
	cancel()

	err := hold.Close(ctx)

	if !errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, fixture.closeErr) {
		t.Fatalf("combined cleanup failure lost: %v", err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestRecoveryHoldMissingLifecycleContext(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)
	hold := fixture.open(t, t.Context())

	var missing context.Context

	if err := hold.Release(missing); !errors.Is(
		err,
		errGuestRecoveryHold,
	) {
		t.Fatalf("missing release context accepted: %v", err)
	}

	if err := hold.Close(missing); !errors.Is(
		err,
		errGuestRecoveryHold,
	) {
		t.Fatalf("missing cleanup context accepted: %v", err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 0)

	if err := hold.Release(t.Context()); err != nil {
		t.Fatalf("subsequent valid release failed: %v", err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestRecoveryHoldExpiredAcquisitionDeadline(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	hold, err := openGuestRecoveryHoldWith(
		ctx,
		fixture.settings,
		fixture.acquire(t, ctx),
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf(
			"expired acquisition accepted: hold=%v err=%v",
			hold,
			err,
		)
	}

	fixture.verifyCounts(t, 0, 0, 0, 0)
}

func TestGuestRecoveryHoldWorkerEarlyFailure(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)
	fixture.immediate = true
	fixture.holdErr = errors.New("early worker failure")

	hold := fixture.open(t, t.Context())

	waitGuestRecoveryHoldTestSignal(t, hold.Done())

	err := hold.Release(t.Context())

	if !errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, fixture.holdErr) {
		t.Fatalf("early worker failure lost: %v", err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestRecoveryHoldReleaseAfterCancelledCleanup(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)
	hold := fixture.open(t, t.Context())

	if err := hold.Close(t.Context()); !errors.Is(
		err,
		context.Canceled,
	) {
		t.Fatalf("cancelled cleanup failed: %v", err)
	}

	err := hold.Release(t.Context())

	if !errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled hold reported successful release: %v", err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 1)
}
