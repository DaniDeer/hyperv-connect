package guest

import (
	"context"
	"errors"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestGuestShutdownHoldUnchangedFinalCounters(t *testing.T) {
	ctx := t.Context()
	fixture := newGuestShutdownHoldTestFixture()
	fixture.final = fixture.initial

	hold := fixture.open(t, ctx)

	startGuestShutdownHoldTestObservation(t, ctx, fixture, hold)

	close(fixture.finish)

	waitGuestShutdownHoldTestSignal(t, hold.Done())

	counters, err := hold.Wait(ctx)

	if err != nil || counters != fixture.initial {
		t.Fatalf("unchanged final counters rejected: %+v %v", counters, err)
	}
}

func TestGuestShutdownHoldCancelledStart(t *testing.T) {
	ctx := t.Context()
	fixture := newGuestShutdownHoldTestFixture()
	hold := fixture.open(t, ctx)

	execution, cancel := context.WithCancel(ctx)
	cancel()

	err := hold.Start(execution)

	if !errors.Is(err, errGuestShutdownHold) ||
		!errors.Is(err, context.Canceled) ||
		hold.Done() != nil {
		t.Fatalf("cancelled observation started: %v", err)
	}

	select {
	case <-fixture.started:
		t.Fatal("cancelled context reached observation")
	default:
	}

	if err := hold.Close(ctx); err != nil || fixture.closures != 1 {
		t.Fatalf("cancelled start prevented cleanup: %v", err)
	}
}

func TestGuestShutdownHoldCombinedAcquisitionCleanupFailure(t *testing.T) {
	fixture := newGuestShutdownHoldTestFixture()

	acquisition := errors.New("acquisition failed")
	cleanup := errors.New("cleanup failed")

	fixture.acquireErr = acquisition
	fixture.closeErr = cleanup

	hold, err := openGuestShutdownHoldWith(
		t.Context(),
		fixture.settings,
		fixture.acquire,
	)

	if hold != nil ||
		!errors.Is(err, errGuestShutdownHold) ||
		!errors.Is(err, acquisition) ||
		!errors.Is(err, cleanup) ||
		fixture.closures != 1 {
		t.Fatalf("combined acquisition failure lost: %v %v", hold, err)
	}
}

func TestGuestShutdownHoldWaitBeforeStart(t *testing.T) {
	ctx := t.Context()
	fixture := newGuestShutdownHoldTestFixture()
	hold := fixture.open(t, ctx)

	counters, err := hold.Wait(ctx)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errInvalidGuestShutdownHold) ||
		hold.Done() != nil ||
		fixture.closures != 0 {
		t.Fatalf("unstarted observation exposed result: %+v %v", counters, err)
	}
}
