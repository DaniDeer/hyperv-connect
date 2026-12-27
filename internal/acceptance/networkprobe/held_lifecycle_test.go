package networkprobe

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

var errHeldLifecycleTestFailure = errors.New(
	"held lifecycle test operation failed",
)

type heldLifecycleTestFixture struct {
	t       *testing.T
	started time.Time
	now     time.Time

	release       chan struct{}
	releaseAt     time.Duration
	releaseClosed bool

	tcpCloseAt       time.Duration
	udpUnavailableAt time.Duration
	udpWork          time.Duration

	polls int
	waits int
	udpAt []time.Duration

	lastPoll time.Duration

	pollErr error
	udpErr  error
	waitErr error

	cancelOnPoll context.CancelFunc
	cancelOnUDP  context.CancelFunc
}

func newHeldLifecycleTestFixture(
	t *testing.T,
) *heldLifecycleTestFixture {
	t.Helper()

	started := time.Unix(1000, 0)

	return &heldLifecycleTestFixture{
		t:       t,
		started: started,
		now:     started,
		release: make(chan struct{}),
	}
}

func (f *heldLifecycleTestFixture) elapsed() time.Duration {
	return f.now.Sub(f.started)
}

func (f *heldLifecycleTestFixture) advance(
	duration time.Duration,
) {
	f.t.Helper()

	if duration < 0 {
		f.t.Fatal("scheduler requested negative elapsed time")
	}

	f.now = f.now.Add(duration)

	if f.releaseAt > 0 &&
		f.elapsed() >= f.releaseAt &&
		!f.releaseClosed {
		close(f.release)
		f.releaseClosed = true
	}
}

func (f *heldLifecycleTestFixture) poll(
	_ context.Context,
	window time.Duration,
) (bool, error) {
	f.t.Helper()

	if window <= 0 || window > heldTCPPollWindow {
		f.t.Fatalf("invalid TCP poll window: %v", window)
	}

	f.polls++

	if f.pollErr != nil {
		return false, f.pollErr
	}

	if f.cancelOnPoll != nil {
		f.cancelOnPoll()
	}

	if f.tcpCloseAt > 0 &&
		f.elapsed()+window >= f.tcpCloseAt {
		remaining := f.tcpCloseAt - f.elapsed()

		if remaining > 0 {
			f.advance(remaining)
		}

		f.lastPoll = f.elapsed()

		return true, nil
	}

	f.advance(window)
	f.lastPoll = f.elapsed()

	return false, nil
}

func (f *heldLifecycleTestFixture) observe(
	_ context.Context,
) (bool, error) {
	f.udpAt = append(f.udpAt, f.elapsed())

	if f.cancelOnUDP != nil {
		f.cancelOnUDP()
	}

	if f.udpErr != nil {
		return false, f.udpErr
	}

	unavailable := f.udpUnavailableAt > 0 &&
		f.elapsed() >= f.udpUnavailableAt

	f.advance(f.udpWork)

	return unavailable, nil
}

func (f *heldLifecycleTestFixture) wait(
	_ context.Context,
	duration time.Duration,
) error {
	f.t.Helper()

	if duration <= 0 || duration > heldTCPPollWindow {
		f.t.Fatalf("invalid lifecycle wait: %v", duration)
	}

	f.waits++

	if f.waitErr != nil {
		return f.waitErr
	}

	f.advance(duration)

	return nil
}

func (f *heldLifecycleTestFixture) operations() heldFlowLifecycleOperations {
	return heldFlowLifecycleOperations{
		now: func() time.Time {
			return f.now
		},
		pollTCP:    f.poll,
		observeUDP: f.observe,
		wait:       f.wait,
	}
}

func (f *heldLifecycleTestFixture) run(
	ctx context.Context,
	mode heldFlowLifecycleMode,
) (heldFlowTransportObservation, error) {
	var release <-chan struct{}

	if mode == heldFlowRecovery {
		release = f.release
	}

	return runHeldFlowLifecycleWith(
		ctx,
		mode,
		release,
		f.operations(),
	)
}

func TestHeldLifecycleTimingContract(t *testing.T) {
	if heldFlowMaxLifetime != 600*time.Second ||
		heldFlowKeepaliveInterval != 15*time.Second {
		t.Fatal("unexpected held flow timing contract")
	}
}

func TestHeldLifecycleShutdownTCPFirst(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	f.tcpCloseAt = 20 * time.Second
	f.udpUnavailableAt = 32 * time.Second
	f.udpWork = 2 * time.Second

	observed, err := f.run(
		t.Context(),
		heldFlowShutdown,
	)

	expectedKeepalives := []time.Duration{
		15 * time.Second,
		32 * time.Second,
	}

	if err != nil ||
		!observed.tcpClosed ||
		!observed.udpUnavailable ||
		f.lastPoll != 20*time.Second ||
		f.elapsed() != 34*time.Second ||
		f.waits == 0 ||
		!slices.Equal(f.udpAt, expectedKeepalives) {
		t.Fatalf(
			"TCP-first shutdown: observed=%+v elapsed=%v UDP=%v err=%v",
			observed, f.elapsed(), f.udpAt, err,
		)
	}
}

func TestHeldLifecycleShutdownUDPFirst(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	f.tcpCloseAt = 40 * time.Second
	f.udpUnavailableAt = 15 * time.Second

	observed, err := f.run(
		t.Context(),
		heldFlowShutdown,
	)

	if err != nil ||
		!observed.tcpClosed ||
		!observed.udpUnavailable ||
		f.elapsed() != 40*time.Second ||
		!slices.Equal(f.udpAt, []time.Duration{
			15 * time.Second,
		}) {
		t.Fatalf(
			"UDP-first shutdown: observed=%+v elapsed=%v UDP=%v err=%v",
			observed, f.elapsed(), f.udpAt, err,
		)
	}
}

func TestHeldLifecycleShutdownSimultaneousLoss(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	f.tcpCloseAt = 15 * time.Second
	f.udpUnavailableAt = 15 * time.Second

	observed, err := f.run(
		t.Context(),
		heldFlowShutdown,
	)

	if err != nil ||
		!observed.tcpClosed ||
		!observed.udpUnavailable ||
		f.elapsed() != 15*time.Second ||
		len(f.udpAt) != 1 {
		t.Fatalf(
			"simultaneous loss: observed=%+v elapsed=%v err=%v",
			observed, f.elapsed(), err,
		)
	}
}

func TestHeldLifecycleRecoveryExplicitRelease(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	f.releaseAt = 18 * time.Second

	observed, err := f.run(
		t.Context(),
		heldFlowRecovery,
	)

	if err != nil ||
		observed.tcpClosed ||
		observed.udpUnavailable ||
		f.elapsed() != 18*time.Second ||
		!slices.Equal(f.udpAt, []time.Duration{
			15 * time.Second,
		}) {
		t.Fatalf(
			"explicit release: observed=%+v elapsed=%v UDP=%v err=%v",
			observed, f.elapsed(), f.udpAt, err,
		)
	}
}

func TestHeldLifecycleRecoveryTCPClosure(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	f.tcpCloseAt = 5 * time.Second
	f.releaseAt = 18 * time.Second

	observed, err := f.run(
		t.Context(),
		heldFlowRecovery,
	)

	if err != nil ||
		!observed.tcpClosed ||
		observed.udpUnavailable ||
		f.elapsed() != 18*time.Second ||
		f.lastPoll != 5*time.Second ||
		f.waits == 0 ||
		len(f.udpAt) != 0 {
		t.Fatalf(
			"recovery TCP closure: observed=%+v elapsed=%v UDP=%v err=%v",
			observed, f.elapsed(), f.udpAt, err,
		)
	}
}

func TestHeldLifecycleRecoveryUDPLoss(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	f.releaseAt = 30 * time.Second
	f.udpUnavailableAt = 15 * time.Second

	observed, err := f.run(
		t.Context(),
		heldFlowRecovery,
	)

	if err != nil ||
		observed.tcpClosed ||
		!observed.udpUnavailable ||
		f.elapsed() != 30*time.Second ||
		!slices.Equal(f.udpAt, []time.Duration{
			15 * time.Second,
		}) {
		t.Fatalf(
			"recovery UDP loss: observed=%+v elapsed=%v UDP=%v err=%v",
			observed, f.elapsed(), f.udpAt, err,
		)
	}
}

func TestHeldLifecycleRecoveryAlreadyReleased(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	close(f.release)
	f.releaseClosed = true

	observed, err := f.run(
		t.Context(),
		heldFlowRecovery,
	)

	if err != nil ||
		observed != (heldFlowTransportObservation{}) ||
		f.polls != 0 ||
		f.waits != 0 ||
		len(f.udpAt) != 0 {
		t.Fatalf(
			"already released: observed=%+v err=%v",
			observed, err,
		)
	}
}

func TestHeldLifecycleShutdownLifetimeExpired(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	f.tcpCloseAt = 20 * time.Second

	observed, err := f.run(
		t.Context(),
		heldFlowShutdown,
	)

	if !errors.Is(err, errHeldFlowLifetimeExceeded) ||
		observed != (heldFlowTransportObservation{}) ||
		f.elapsed() != heldFlowMaxLifetime {
		t.Fatalf(
			"shutdown lifetime: observed=%+v elapsed=%v err=%v",
			observed, f.elapsed(), err,
		)
	}

	for _, scheduled := range f.udpAt {
		if scheduled >= heldFlowMaxLifetime {
			t.Fatal("keepalive started after lifetime expiration")
		}
	}
}

func TestHeldLifecycleRecoveryLifetimeExpired(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	f.tcpCloseAt = 5 * time.Second

	observed, err := f.run(
		t.Context(),
		heldFlowRecovery,
	)

	if !errors.Is(err, errHeldFlowLifetimeExceeded) ||
		observed != (heldFlowTransportObservation{}) ||
		f.elapsed() != heldFlowMaxLifetime ||
		f.lastPoll != 5*time.Second ||
		len(f.udpAt) != 0 {
		t.Fatalf(
			"recovery lifetime: observed=%+v elapsed=%v err=%v",
			observed, f.elapsed(), err,
		)
	}
}

func TestHeldLifecyclePollFailure(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	f.pollErr = errHeldLifecycleTestFailure

	observed, err := f.run(
		t.Context(),
		heldFlowShutdown,
	)

	if !errors.Is(err, errHeldLifecycleTestFailure) ||
		observed != (heldFlowTransportObservation{}) ||
		f.polls != 1 ||
		len(f.udpAt) != 0 {
		t.Fatalf("poll failure: observed=%+v err=%v",
			observed, err)
	}
}

func TestHeldLifecycleUDPFailure(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	f.udpErr = errHeldLifecycleTestFailure

	observed, err := f.run(
		t.Context(),
		heldFlowShutdown,
	)

	if !errors.Is(err, errHeldLifecycleTestFailure) ||
		observed != (heldFlowTransportObservation{}) ||
		!slices.Equal(f.udpAt, []time.Duration{
			15 * time.Second,
		}) {
		t.Fatalf("UDP failure: observed=%+v err=%v",
			observed, err)
	}
}

func TestHeldLifecycleWaitFailure(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	f.tcpCloseAt = time.Second
	f.waitErr = errHeldLifecycleTestFailure

	observed, err := f.run(
		t.Context(),
		heldFlowShutdown,
	)

	if !errors.Is(err, errHeldLifecycleTestFailure) ||
		observed != (heldFlowTransportObservation{}) ||
		f.waits != 1 ||
		len(f.udpAt) != 0 {
		t.Fatalf("wait failure: observed=%+v err=%v",
			observed, err)
	}
}

func TestHeldLifecycleCancelledBeforeStart(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	observed, err := f.run(ctx, heldFlowShutdown)

	if !errors.Is(err, context.Canceled) ||
		observed != (heldFlowTransportObservation{}) ||
		f.polls != 0 ||
		f.waits != 0 ||
		len(f.udpAt) != 0 {
		t.Fatalf("cancelled lifecycle: observed=%+v err=%v",
			observed, err)
	}
}

func TestHeldLifecycleCancellationDuringPoll(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.tcpCloseAt = time.Second
	f.cancelOnPoll = cancel

	observed, err := f.run(ctx, heldFlowShutdown)

	if !errors.Is(err, context.Canceled) ||
		observed != (heldFlowTransportObservation{}) ||
		f.polls != 1 ||
		len(f.udpAt) != 0 {
		t.Fatalf("cancelled poll: observed=%+v err=%v",
			observed, err)
	}
}

func TestHeldLifecycleCancellationDuringUDP(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.tcpCloseAt = time.Second
	f.udpUnavailableAt = 15 * time.Second
	f.cancelOnUDP = cancel

	observed, err := f.run(ctx, heldFlowShutdown)

	if !errors.Is(err, context.Canceled) ||
		observed != (heldFlowTransportObservation{}) ||
		len(f.udpAt) != 1 {
		t.Fatalf("cancelled UDP: observed=%+v err=%v",
			observed, err)
	}
}

func TestHeldLifecycleInvalidMode(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	for _, mode := range []heldFlowLifecycleMode{0, 255} {
		observed, err := runHeldFlowLifecycleWith(
			t.Context(),
			mode,
			nil,
			f.operations(),
		)

		if observed != (heldFlowTransportObservation{}) ||
			err == nil {
			t.Fatal("invalid held lifecycle mode accepted")
		}
	}

	if f.polls != 0 ||
		f.waits != 0 ||
		len(f.udpAt) != 0 {
		t.Fatal("invalid mode performed flow operations")
	}
}

func TestHeldLifecycleInvalidReleaseContract(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	cases := []struct {
		mode    heldFlowLifecycleMode
		release <-chan struct{}
	}{
		{heldFlowRecovery, nil},
		{heldFlowShutdown, f.release},
	}

	for _, tc := range cases {
		observed, err := runHeldFlowLifecycleWith(
			t.Context(),
			tc.mode,
			tc.release,
			f.operations(),
		)

		if observed != (heldFlowTransportObservation{}) ||
			err == nil {
			t.Fatal("invalid release contract accepted")
		}
	}

	if f.polls != 0 ||
		f.waits != 0 ||
		len(f.udpAt) != 0 {
		t.Fatal("invalid release performed flow operations")
	}
}

func TestHeldLifecycleInvalidDependencies(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	variants := []heldFlowLifecycleOperations{
		{},
		f.operations(),
		f.operations(),
		f.operations(),
		f.operations(),
	}

	variants[1].now = nil
	variants[2].pollTCP = nil
	variants[3].observeUDP = nil
	variants[4].wait = nil

	for _, ops := range variants {
		observed, err := runHeldFlowLifecycleWith(
			t.Context(),
			heldFlowShutdown,
			nil,
			ops,
		)

		if observed != (heldFlowTransportObservation{}) ||
			err == nil {
			t.Fatal("invalid lifecycle dependencies accepted")
		}
	}

	if f.polls != 0 ||
		f.waits != 0 ||
		len(f.udpAt) != 0 {
		t.Fatal("invalid dependencies performed operations")
	}
}
