package guest

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

type guestRecoveryHoldTestFixture struct {
	settings networkprobe.ExternalProbeSettings
	initial  receipt.Counters

	acquisitions atomic.Int32
	observations atomic.Int32
	holds        atomic.Int32
	closes       atomic.Int32

	started chan struct{}
	closed  chan struct{}

	acquireErr error
	holdErr    error
	closeErr   error
	immediate  bool
}

func newGuestRecoveryHoldTestFixture(
	t *testing.T,
) *guestRecoveryHoldTestFixture {
	t.Helper()

	return &guestRecoveryHoldTestFixture{
		settings: newGuestInitialPhaseTestFixture(t).external,
		initial: receipt.Counters{
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         33,
			ReceivedBytes:     41,
		},
		started: make(chan struct{}),
		closed:  make(chan struct{}),
	}
}

func (fixture *guestRecoveryHoldTestFixture) flow() guestRecoveryHeldFlow {
	return guestRecoveryHeldFlow{
		counters: func() receipt.Counters {
			fixture.observations.Add(1)

			return fixture.initial
		},
		holdForRecovery: func(
			ctx context.Context,
			release <-chan struct{},
		) error {
			if fixture.holds.Add(1) == 1 {
				close(fixture.started)
			}

			if fixture.immediate {
				return fixture.holdErr
			}

			select {
			case <-release:
				return fixture.holdErr

			case <-ctx.Done():
				return errors.Join(ctx.Err(), fixture.holdErr)
			}
		},
		closeFlow: func() error {
			if fixture.closes.Add(1) == 1 {
				close(fixture.closed)
			}

			return fixture.closeErr
		},
	}
}

func (fixture *guestRecoveryHoldTestFixture) acquire(
	t *testing.T,
	expected context.Context,
) guestRecoveryHoldAcquire {
	t.Helper()

	return func(
		ctx context.Context,
		settings networkprobe.ExternalProbeSettings,
	) (guestRecoveryHeldFlow, error) {
		if ctx != expected || settings != fixture.settings {
			t.Fatal("incorrect held flow acquisition binding")
		}

		fixture.acquisitions.Add(1)

		return fixture.flow(), fixture.acquireErr
	}
}

func waitGuestRecoveryHoldTestSignal(
	t *testing.T,
	signal <-chan struct{},
) {
	t.Helper()

	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()

	select {
	case <-signal:

	case <-timer.C:
		t.Fatal("recovery hold test signal timed out")
	}
}

func (fixture *guestRecoveryHoldTestFixture) open(
	t *testing.T,
	ctx context.Context,
) *guestRecoveryHold {
	t.Helper()

	hold, err := openGuestRecoveryHoldWith(
		ctx,
		fixture.settings,
		fixture.acquire(t, ctx),
	)

	if err != nil || hold == nil {
		t.Fatalf("recovery hold acquisition failed: %v", err)
	}

	if hold.Done() == nil {
		t.Fatal("missing recovery hold completion channel")
	}

	waitGuestRecoveryHoldTestSignal(t, fixture.started)

	return hold
}

func (fixture *guestRecoveryHoldTestFixture) verifyCounts(
	t *testing.T,
	acquisitions int32,
	observations int32,
	holds int32,
	closes int32,
) {
	t.Helper()

	if fixture.acquisitions.Load() != acquisitions ||
		fixture.observations.Load() != observations ||
		fixture.holds.Load() != holds ||
		fixture.closes.Load() != closes {
		t.Fatalf(
			"unexpected lifecycle counts: acquire=%d counters=%d hold=%d close=%d",
			fixture.acquisitions.Load(),
			fixture.observations.Load(),
			fixture.holds.Load(),
			fixture.closes.Load(),
		)
	}
}

func TestGuestRecoveryHoldTimingContract(t *testing.T) {
	if guestRecoveryHoldReleaseTimeout != 10*time.Second ||
		guestRecoveryHoldCleanupTimeout != 10*time.Second {
		t.Fatal("unexpected recovery hold timing contract")
	}
}

func TestGuestRecoveryHoldRelease(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	hold := fixture.open(t, t.Context())

	fixture.verifyCounts(t, 1, 1, 1, 0)

	select {
	case <-hold.Done():
		t.Fatal("worker completed before coordinated release")

	default:
	}

	if err := hold.Release(t.Context()); err != nil {
		t.Fatalf("coordinated release failed: %v", err)
	}

	waitGuestRecoveryHoldTestSignal(t, hold.Done())
	waitGuestRecoveryHoldTestSignal(t, fixture.closed)

	fixture.verifyCounts(t, 1, 1, 1, 1)

	if err := hold.Release(t.Context()); err != nil {
		t.Fatalf("repeated release failed: %v", err)
	}

	if err := hold.Close(t.Context()); err != nil {
		t.Fatalf("close after successful release failed: %v", err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestRecoveryHoldClose(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	hold := fixture.open(t, t.Context())

	err := hold.Close(t.Context())

	if !errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("worker cancellation lost: %v", err)
	}

	waitGuestRecoveryHoldTestSignal(t, hold.Done())
	waitGuestRecoveryHoldTestSignal(t, fixture.closed)

	fixture.verifyCounts(t, 1, 1, 1, 1)

	if t.Context().Err() != nil {
		t.Fatalf("caller context terminated: %v", t.Context().Err())
	}

	err = hold.Close(t.Context())

	if !errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("repeated cleanup result changed: %v", err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestRecoveryHoldReleaseFailure(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	fixture.holdErr = errors.New("held flow observation failed")
	fixture.closeErr = errors.New("held flow closure failed")

	hold := fixture.open(t, t.Context())

	err := hold.Release(t.Context())

	if !errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, fixture.holdErr) ||
		!errors.Is(err, fixture.closeErr) {
		t.Fatalf("combined release failure lost: %v", err)
	}

	waitGuestRecoveryHoldTestSignal(t, hold.Done())

	fixture.verifyCounts(t, 1, 1, 1, 1)

	err = hold.Close(t.Context())

	if !errors.Is(err, fixture.holdErr) ||
		!errors.Is(err, fixture.closeErr) {
		t.Fatalf("completed release failure changed: %v", err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestRecoveryHoldUnexpectedCompletion(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)
	fixture.immediate = true

	hold := fixture.open(t, t.Context())

	waitGuestRecoveryHoldTestSignal(t, hold.Done())

	if err := hold.Release(t.Context()); !errors.Is(
		err,
		errGuestRecoveryHold,
	) {
		t.Fatalf("premature worker completion accepted: %v", err)
	}

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestRecoveryHoldAcquisitionFailure(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	fixture.acquireErr = errors.New("partial flow acquisition failed")
	fixture.closeErr = errors.New("partial flow cleanup failed")

	hold, err := openGuestRecoveryHoldWith(
		t.Context(),
		fixture.settings,
		fixture.acquire(t, t.Context()),
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, fixture.acquireErr) ||
		!errors.Is(err, fixture.closeErr) {
		t.Fatalf("acquisition failure lost: hold=%v err=%v", hold, err)
	}

	fixture.verifyCounts(t, 1, 0, 0, 1)
}

func TestGuestRecoveryHoldMissingAcquisition(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	hold, err := openGuestRecoveryHoldWith(
		t.Context(),
		fixture.settings,
		func(
			context.Context,
			networkprobe.ExternalProbeSettings,
		) (guestRecoveryHeldFlow, error) {
			fixture.acquisitions.Add(1)

			return guestRecoveryHeldFlow{}, nil
		},
	)

	if hold != nil || !errors.Is(err, errGuestRecoveryHold) {
		t.Fatalf("missing acquisition accepted: hold=%v err=%v", hold, err)
	}

	fixture.verifyCounts(t, 1, 0, 0, 0)
}

func TestGuestRecoveryHoldInvalidFlowContract(t *testing.T) {
	tests := []struct {
		name       string
		invalidate func(*guestRecoveryHeldFlow)
		closes     int32
	}{
		{
			name: "missing-counters",
			invalidate: func(flow *guestRecoveryHeldFlow) {
				flow.counters = nil
			},
			closes: 1,
		},
		{
			name: "missing-hold",
			invalidate: func(flow *guestRecoveryHeldFlow) {
				flow.holdForRecovery = nil
			},
			closes: 1,
		},
		{
			name: "missing-close",
			invalidate: func(flow *guestRecoveryHeldFlow) {
				flow.closeFlow = nil
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newGuestRecoveryHoldTestFixture(t)

			acquire := fixture.acquire(t, t.Context())

			hold, err := openGuestRecoveryHoldWith(
				t.Context(),
				fixture.settings,
				func(
					ctx context.Context,
					settings networkprobe.ExternalProbeSettings,
				) (guestRecoveryHeldFlow, error) {
					flow, err := acquire(ctx, settings)
					test.invalidate(&flow)

					return flow, err
				},
			)

			if hold != nil || !errors.Is(err, errGuestRecoveryHold) {
				t.Fatalf("invalid flow accepted: hold=%v err=%v", hold, err)
			}

			fixture.verifyCounts(t, 1, 0, 0, test.closes)
		})
	}
}

func TestGuestRecoveryHoldInvalidCounters(t *testing.T) {
	tests := map[string]receipt.Counters{
		"zero": {},
		"multiple": {
			SentDatagrams:     2,
			ReceivedDatagrams: 2,
			SentBytes:         66,
			ReceivedBytes:     82,
		},
		"unbalanced": {
			SentDatagrams:     1,
			ReceivedDatagrams: 0,
			SentBytes:         33,
			ReceivedBytes:     41,
		},
		"missing-sent-bytes": {
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			ReceivedBytes:     41,
		},
		"missing-received-bytes": {
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         33,
		},
		"negative-bytes": {
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         -1,
			ReceivedBytes:     41,
		},
	}

	for name, counters := range tests {
		t.Run(name, func(t *testing.T) {
			fixture := newGuestRecoveryHoldTestFixture(t)
			fixture.initial = counters

			hold, err := openGuestRecoveryHoldWith(
				t.Context(),
				fixture.settings,
				fixture.acquire(t, t.Context()),
			)

			if hold != nil ||
				!errors.Is(err, errGuestRecoveryHold) ||
				!errors.Is(err, errInvalidGuestRecoveryHoldCounters) {
				t.Fatalf(
					"invalid initial counters accepted: hold=%v err=%v",
					hold,
					err,
				)
			}

			fixture.verifyCounts(t, 1, 1, 0, 1)
		})
	}
}

func TestGuestRecoveryHoldCancelledBeforeStart(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	hold, err := openGuestRecoveryHoldWith(
		ctx,
		fixture.settings,
		fixture.acquire(t, ctx),
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf(
			"cancelled acquisition executed: hold=%v err=%v",
			hold,
			err,
		)
	}

	fixture.verifyCounts(t, 0, 0, 0, 0)
}

func TestGuestRecoveryHoldCancelledAfterAcquisition(t *testing.T) {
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
			cancel()

			return flow, err
		},
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf(
			"cancelled acquired flow transferred: hold=%v err=%v",
			hold,
			err,
		)
	}

	fixture.verifyCounts(t, 1, 0, 0, 1)
}

func TestGuestRecoveryHoldParentCancellation(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	hold := fixture.open(t, ctx)

	cancel()

	err := hold.Close(ctx)

	if !errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("parent cancellation cleanup lost: %v", err)
	}

	waitGuestRecoveryHoldTestSignal(t, hold.Done())
	waitGuestRecoveryHoldTestSignal(t, fixture.closed)

	fixture.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestRecoveryHoldInvalidSettings(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	settings := fixture.settings
	settings.DNSRCode = 16

	hold, err := openGuestRecoveryHoldWith(
		t.Context(),
		settings,
		fixture.acquire(t, t.Context()),
	)

	if hold != nil || !errors.Is(err, errGuestRecoveryHold) {
		t.Fatalf("invalid settings accepted: hold=%v err=%v", hold, err)
	}

	fixture.verifyCounts(t, 0, 0, 0, 0)
}

func TestGuestRecoveryHoldInvalidDependencies(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	hold, err := openGuestRecoveryHoldWith(
		t.Context(),
		fixture.settings,
		nil,
	)

	if hold != nil || !errors.Is(err, errGuestRecoveryHold) {
		t.Fatalf("missing acquisition accepted: hold=%v err=%v", hold, err)
	}

	var missing context.Context

	hold, err = openGuestRecoveryHoldWith(
		missing,
		fixture.settings,
		fixture.acquire(t, t.Context()),
	)

	if hold != nil || !errors.Is(err, errGuestRecoveryHold) {
		t.Fatalf("missing context accepted: hold=%v err=%v", hold, err)
	}

	fixture.verifyCounts(t, 0, 0, 0, 0)
}

func TestGuestRecoveryHoldInvalidHandle(t *testing.T) {
	for _, hold := range []*guestRecoveryHold{
		nil,
		{},
	} {
		if hold.Done() != nil {
			t.Fatal("invalid handle exposed a completion channel")
		}

		if err := hold.Release(t.Context()); !errors.Is(
			err,
			errGuestRecoveryHold,
		) {
			t.Fatalf("invalid release handle accepted: %v", err)
		}

		if err := hold.Close(t.Context()); !errors.Is(
			err,
			errGuestRecoveryHold,
		) {
			t.Fatalf("invalid cleanup handle accepted: %v", err)
		}
	}
}
