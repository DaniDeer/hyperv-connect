package guest

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var errGuestShutdownHoldTestFailure = errors.New(
	"shutdown held flow test failure",
)

type guestShutdownHoldTestFixture struct {
	settings networkprobe.ExternalProbeSettings

	flow *guestShutdownHeldFlow

	initial receipt.Counters
	final   receipt.Counters

	started  chan struct{}
	finish   chan struct{}
	observed bool

	acquisitions int
	counterCalls int
	closures     int

	acquireErr error
	observeErr error
	closeErr   error

	cancelAcquire      context.CancelFunc
	ignoreCancellation bool
}

func newGuestShutdownHoldTestFixture() *guestShutdownHoldTestFixture {
	fixture := &guestShutdownHoldTestFixture{
		settings: networkprobe.ExternalProbeSettings{
			Source: netip.MustParseAddr("192.0.2.2"),
			TCPAllowed: [2]netip.AddrPort{
				netip.MustParseAddrPort("192.0.2.10:9001"),
				netip.MustParseAddrPort("192.0.2.10:9002"),
			},
			TCPDenied: netip.MustParseAddrPort(
				"192.0.2.10:9003",
			),
			UDPEcho: netip.MustParseAddrPort(
				"192.0.2.1:9000",
			),
			UDPAllowed: netip.MustParseAddrPort(
				"192.0.2.10:53",
			),
			UDPDenied: netip.MustParseAddrPort(
				"192.0.2.10:5353",
			),
			DNSRCode: 3,
		},
		initial: receipt.Counters{
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         33,
			ReceivedBytes:     41,
		},
		final: receipt.Counters{
			SentDatagrams:     3,
			ReceivedDatagrams: 3,
			SentBytes:         99,
			ReceivedBytes:     123,
		},
		started: make(chan struct{}),
		finish:  make(chan struct{}),
	}

	fixture.flow = &guestShutdownHeldFlow{
		counters: fixture.counters,
		observe:  fixture.observe,
		close:    fixture.close,
	}

	return fixture
}

func (fixture *guestShutdownHoldTestFixture) acquire(
	_ context.Context,
	settings networkprobe.ExternalProbeSettings,
) (*guestShutdownHeldFlow, error) {
	fixture.acquisitions++

	if settings != fixture.settings {
		return nil, errGuestShutdownHoldTestFailure
	}

	if fixture.cancelAcquire != nil {
		fixture.cancelAcquire()
	}

	return fixture.flow, fixture.acquireErr
}

func (fixture *guestShutdownHoldTestFixture) counters() receipt.Counters {
	fixture.counterCalls++

	if fixture.observed {
		return fixture.final
	}

	return fixture.initial
}

func (fixture *guestShutdownHoldTestFixture) observe(
	ctx context.Context,
) error {
	close(fixture.started)

	if fixture.ignoreCancellation {
		<-fixture.finish
	} else {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-fixture.finish:
		}
	}

	fixture.observed = true

	return fixture.observeErr
}

func (fixture *guestShutdownHoldTestFixture) close() error {
	fixture.closures++

	return fixture.closeErr
}

func (fixture *guestShutdownHoldTestFixture) open(
	t *testing.T,
	ctx context.Context,
) *guestShutdownHold {
	t.Helper()

	hold, err := openGuestShutdownHoldWith(
		ctx,
		fixture.settings,
		fixture.acquire,
	)

	if err != nil || hold == nil {
		t.Fatalf("shutdown held flow acquisition: hold=%v err=%v", hold, err)
	}

	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(
			context.WithoutCancel(ctx),
			5*time.Second,
		)
		defer cancel()

		if err := hold.Close(cleanup); err != nil &&
			!errors.Is(err, fixture.closeErr) {
			t.Errorf("shutdown held flow cleanup: %v", err)
		}
	})

	return hold
}

func waitGuestShutdownHoldTestSignal(
	t *testing.T,
	signal <-chan struct{},
) {
	t.Helper()

	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()

	select {
	case <-signal:
	case <-timer.C:
		t.Fatal("shutdown held flow notification did not arrive")
	}
}

func startGuestShutdownHoldTestObservation(
	t *testing.T,
	ctx context.Context,
	fixture *guestShutdownHoldTestFixture,
	hold *guestShutdownHold,
) {
	t.Helper()

	if err := hold.Start(ctx); err != nil {
		t.Fatalf("start shutdown observation: %v", err)
	}

	waitGuestShutdownHoldTestSignal(t, fixture.started)

	if hold.Done() == nil {
		t.Fatal("missing observation completion notification")
	}
}

func TestGuestShutdownHoldTimingContract(t *testing.T) {
	if guestShutdownHoldLifetime != 600*time.Second {
		t.Fatalf("unexpected held flow lifetime: %v", guestShutdownHoldLifetime)
	}
}

func TestGuestShutdownHoldLifecycle(t *testing.T) {
	ctx := t.Context()
	fixture := newGuestShutdownHoldTestFixture()
	hold := fixture.open(t, ctx)

	if hold.ReadyCounters() != fixture.initial ||
		hold.Done() != nil ||
		fixture.acquisitions != 1 ||
		fixture.counterCalls != 1 {
		t.Fatal("incorrect initial shutdown ownership")
	}

	startGuestShutdownHoldTestObservation(t, ctx, fixture, hold)

	if err := hold.Start(ctx); !errors.Is(
		err,
		errInvalidGuestShutdownHold,
	) {
		t.Fatalf("repeated observation accepted: %v", err)
	}

	if hold.ReadyCounters() != fixture.initial {
		t.Fatal("initial exchange snapshot changed")
	}

	close(fixture.finish)

	waitGuestShutdownHoldTestSignal(t, hold.Done())

	counters, err := hold.Wait(ctx)
	if err != nil || counters != fixture.final ||
		fixture.closures != 0 {
		t.Fatalf("unexpected observation result: %+v %v", counters, err)
	}

	if hold.ReadyCounters() != fixture.initial {
		t.Fatal("final counters replaced initial snapshot")
	}

	repeated, err := hold.Wait(ctx)
	if err != nil || repeated != counters {
		t.Fatalf("observation result changed: %+v %v", repeated, err)
	}

	if err := hold.Close(ctx); err != nil {
		t.Fatal(err)
	}

	if err := hold.Close(ctx); err != nil || fixture.closures != 1 {
		t.Fatalf("incorrect repeated cleanup: %d %v", fixture.closures, err)
	}
}

func TestGuestShutdownHoldCloseBeforeStart(t *testing.T) {
	ctx := t.Context()
	fixture := newGuestShutdownHoldTestFixture()
	hold := fixture.open(t, ctx)

	if err := hold.Close(ctx); err != nil || fixture.closures != 1 {
		t.Fatalf("unstarted hold cleanup: %d %v", fixture.closures, err)
	}

	select {
	case <-fixture.started:
		t.Fatal("cleanup started an observation")
	default:
	}

	if err := hold.Start(ctx); !errors.Is(
		err,
		errInvalidGuestShutdownHold,
	) {
		t.Fatalf("closed hold accepted observation: %v", err)
	}
}

func TestGuestShutdownHoldAcquisitionFailure(t *testing.T) {
	fixture := newGuestShutdownHoldTestFixture()
	fixture.acquireErr = errGuestShutdownHoldTestFailure

	hold, err := openGuestShutdownHoldWith(
		t.Context(),
		fixture.settings,
		fixture.acquire,
	)

	if hold != nil ||
		!errors.Is(err, errGuestShutdownHold) ||
		!errors.Is(err, errGuestShutdownHoldTestFailure) ||
		fixture.acquisitions != 1 ||
		fixture.closures != 1 ||
		fixture.counterCalls != 0 {
		t.Fatalf("incorrect partial acquisition cleanup: %v %v", hold, err)
	}
}

func TestGuestShutdownHoldMissingAcquisition(t *testing.T) {
	fixture := newGuestShutdownHoldTestFixture()
	fixture.flow = nil

	hold, err := openGuestShutdownHoldWith(
		t.Context(),
		fixture.settings,
		fixture.acquire,
	)

	if hold != nil ||
		!errors.Is(err, errGuestShutdownHold) ||
		fixture.acquisitions != 1 ||
		fixture.closures != 0 {
		t.Fatalf("missing acquired flow: %v %v", hold, err)
	}
}

func TestGuestShutdownHoldInvalidAcquisition(t *testing.T) {
	fixture := newGuestShutdownHoldTestFixture()
	fixture.flow.observe = nil

	hold, err := openGuestShutdownHoldWith(
		t.Context(),
		fixture.settings,
		fixture.acquire,
	)

	if hold != nil ||
		!errors.Is(err, errGuestShutdownHold) ||
		fixture.closures != 1 ||
		fixture.counterCalls != 0 {
		t.Fatalf("invalid acquired flow: %v %v", hold, err)
	}
}

func TestGuestShutdownHoldInvalidCounters(t *testing.T) {
	for _, counters := range []receipt.Counters{
		{},
		{
			SentDatagrams:     2,
			ReceivedDatagrams: 2,
			SentBytes:         66,
			ReceivedBytes:     82,
		},
		{
			SentDatagrams:     1,
			ReceivedDatagrams: 0,
			SentBytes:         33,
			ReceivedBytes:     41,
		},
		{
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         -1,
			ReceivedBytes:     41,
		},
	} {
		fixture := newGuestShutdownHoldTestFixture()
		fixture.initial = counters

		hold, err := openGuestShutdownHoldWith(
			t.Context(),
			fixture.settings,
			fixture.acquire,
		)

		if hold != nil ||
			!errors.Is(err, errGuestShutdownHold) ||
			fixture.closures != 1 ||
			fixture.counterCalls != 1 {
			t.Fatalf("invalid initial counters accepted: %+v %v", counters, err)
		}
	}
}

func TestGuestShutdownHoldCancelledBeforeAcquisition(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	fixture := newGuestShutdownHoldTestFixture()

	hold, err := openGuestShutdownHoldWith(
		ctx,
		fixture.settings,
		fixture.acquire,
	)

	if hold != nil ||
		!errors.Is(err, errGuestShutdownHold) ||
		!errors.Is(err, context.Canceled) ||
		fixture.acquisitions != 0 {
		t.Fatalf("cancelled acquisition executed: %v %v", hold, err)
	}
}

func TestGuestShutdownHoldCancelledAfterAcquisition(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	fixture := newGuestShutdownHoldTestFixture()
	fixture.cancelAcquire = cancel

	hold, err := openGuestShutdownHoldWith(
		ctx,
		fixture.settings,
		fixture.acquire,
	)

	if hold != nil ||
		!errors.Is(err, errGuestShutdownHold) ||
		!errors.Is(err, context.Canceled) ||
		fixture.acquisitions != 1 ||
		fixture.closures != 1 {
		t.Fatalf("cancelled ownership transfer: %v %v", hold, err)
	}
}

func TestGuestShutdownHoldObservationFailure(t *testing.T) {
	ctx := t.Context()
	fixture := newGuestShutdownHoldTestFixture()
	fixture.observeErr = errGuestShutdownHoldTestFailure

	hold := fixture.open(t, ctx)

	startGuestShutdownHoldTestObservation(t, ctx, fixture, hold)

	close(fixture.finish)

	waitGuestShutdownHoldTestSignal(t, hold.Done())

	counters, err := hold.Wait(ctx)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestShutdownHold) ||
		!errors.Is(err, errGuestShutdownHoldTestFailure) ||
		fixture.closures != 0 {
		t.Fatalf("incorrect observation failure: %+v %v", counters, err)
	}

	if err := hold.Close(ctx); err != nil || fixture.closures != 1 {
		t.Fatalf("observation failure prevented cleanup: %v", err)
	}
}

func TestGuestShutdownHoldInvalidFinalCounters(t *testing.T) {
	ctx := t.Context()
	fixture := newGuestShutdownHoldTestFixture()

	fixture.final = receipt.Counters{
		SentDatagrams:     1,
		ReceivedDatagrams: 1,
		SentBytes:         32,
		ReceivedBytes:     41,
	}

	hold := fixture.open(t, ctx)

	startGuestShutdownHoldTestObservation(t, ctx, fixture, hold)

	close(fixture.finish)

	waitGuestShutdownHoldTestSignal(t, hold.Done())

	counters, err := hold.Wait(ctx)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestShutdownHold) {
		t.Fatalf("regressing final counters accepted: %+v %v", counters, err)
	}
}

func TestGuestShutdownHoldCancelledWait(t *testing.T) {
	ctx := t.Context()
	fixture := newGuestShutdownHoldTestFixture()
	hold := fixture.open(t, ctx)

	startGuestShutdownHoldTestObservation(t, ctx, fixture, hold)

	waitContext, cancel := context.WithCancel(ctx)
	cancel()

	counters, err := hold.Wait(waitContext)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestShutdownHold) ||
		!errors.Is(err, context.Canceled) ||
		fixture.closures != 0 {
		t.Fatalf("cancelled observation wait: %+v %v", counters, err)
	}

	select {
	case <-hold.Done():
		t.Fatal("cancelled wait terminated independent observation")
	default:
	}

	close(fixture.finish)

	waitGuestShutdownHoldTestSignal(t, hold.Done())

	counters, err = hold.Wait(ctx)

	if err != nil || counters != fixture.final {
		t.Fatalf("independent observation unsuccessful: %+v %v", counters, err)
	}
}

func TestGuestShutdownHoldCloseCancelsObservation(t *testing.T) {
	ctx := t.Context()
	fixture := newGuestShutdownHoldTestFixture()
	hold := fixture.open(t, ctx)

	startGuestShutdownHoldTestObservation(t, ctx, fixture, hold)

	if err := hold.Close(ctx); err != nil {
		t.Fatalf("cancelled observation cleanup: %v", err)
	}

	select {
	case <-hold.Done():
	default:
		t.Fatal("cleanup returned before observation termination")
	}

	if fixture.closures != 1 {
		t.Fatalf("unexpected socket release count: %d", fixture.closures)
	}
}

func TestGuestShutdownHoldCloseDeadlineAndRetry(t *testing.T) {
	ctx := t.Context()
	fixture := newGuestShutdownHoldTestFixture()
	fixture.ignoreCancellation = true

	hold := fixture.open(t, ctx)

	// Ensure the deliberately delayed fixture can always terminate,
	// including when an assertion fails before explicit release.
	defer func() {
		select {
		case <-fixture.finish:
		default:
			close(fixture.finish)
		}
	}()

	startGuestShutdownHoldTestObservation(t, ctx, fixture, hold)

	cleanup, cancel := context.WithTimeout(
		ctx,
		30*time.Millisecond,
	)
	defer cancel()

	err := hold.Close(cleanup)

	if !errors.Is(err, errGuestShutdownHold) ||
		!errors.Is(err, context.DeadlineExceeded) ||
		fixture.closures != 0 {
		t.Fatalf("premature socket cleanup: %d %v", fixture.closures, err)
	}

	select {
	case <-hold.Done():
		t.Fatal("delayed observation terminated unexpectedly")
	default:
	}

	close(fixture.finish)

	waitGuestShutdownHoldTestSignal(t, hold.Done())

	if err := hold.Close(ctx); err != nil || fixture.closures != 1 {
		t.Fatalf("cleanup retry failed: %d %v", fixture.closures, err)
	}
}

func TestGuestShutdownHoldCloseFailure(t *testing.T) {
	ctx := t.Context()
	fixture := newGuestShutdownHoldTestFixture()
	fixture.closeErr = errGuestShutdownHoldTestFailure

	hold := fixture.open(t, ctx)

	for range 2 {
		err := hold.Close(ctx)

		if !errors.Is(err, errGuestShutdownHold) ||
			!errors.Is(err, errGuestShutdownHoldTestFailure) ||
			fixture.closures != 1 {
			t.Fatalf("cleanup failure not preserved: %d %v", fixture.closures, err)
		}
	}
}

func TestGuestShutdownHoldInvalidDependencies(t *testing.T) {
	fixture := newGuestShutdownHoldTestFixture()

	var missing context.Context

	for _, test := range []struct {
		ctx      context.Context
		settings networkprobe.ExternalProbeSettings
		acquire  guestShutdownHoldAcquire
	}{
		{
			ctx:      missing,
			settings: fixture.settings,
			acquire:  fixture.acquire,
		},
		{
			ctx:     t.Context(),
			acquire: fixture.acquire,
		},
		{
			ctx:      t.Context(),
			settings: fixture.settings,
		},
	} {
		hold, err := openGuestShutdownHoldWith(
			test.ctx,
			test.settings,
			test.acquire,
		)

		if hold != nil ||
			!errors.Is(err, errInvalidGuestShutdownHold) ||
			fixture.acquisitions != 0 {
			t.Fatalf("invalid dependencies accepted: %v %v", hold, err)
		}
	}
}

func TestGuestShutdownHoldInvalidHandle(t *testing.T) {
	for _, hold := range []*guestShutdownHold{
		nil,
		{},
	} {
		if hold.ReadyCounters() != (receipt.Counters{}) ||
			hold.Done() != nil {
			t.Fatal("invalid handle exposed ownership")
		}

		if err := hold.Start(t.Context()); !errors.Is(
			err,
			errInvalidGuestShutdownHold,
		) {
			t.Fatalf("invalid handle started observation: %v", err)
		}

		counters, err := hold.Wait(t.Context())

		if counters != (receipt.Counters{}) ||
			!errors.Is(err, errInvalidGuestShutdownHold) {
			t.Fatalf("invalid handle exposed result: %+v %v", counters, err)
		}

		if err := hold.Close(t.Context()); !errors.Is(
			err,
			errInvalidGuestShutdownHold,
		) {
			t.Fatalf("invalid handle accepted cleanup: %v", err)
		}
	}
}
