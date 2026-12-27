package networkprobe

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestHeldLifecycleReleaseAtLifetimeBoundary(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	f.releaseAt = heldFlowMaxLifetime

	observed, err := f.run(
		t.Context(),
		heldFlowRecovery,
	)

	if observed != (heldFlowTransportObservation{}) ||
		!errors.Is(err, errHeldFlowLifetimeExceeded) ||
		!f.releaseClosed {
		t.Fatalf(
			"late release: observed=%+v err=%v",
			observed, err,
		)
	}
}

func TestHeldLifecycleTransportLossAtLifetimeBoundary(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	f.udpUnavailableAt = 15 * time.Second
	f.tcpCloseAt = heldFlowMaxLifetime

	observed, err := f.run(
		t.Context(),
		heldFlowShutdown,
	)

	if observed != (heldFlowTransportObservation{}) ||
		!errors.Is(err, errHeldFlowLifetimeExceeded) ||
		f.elapsed() != heldFlowMaxLifetime {
		t.Fatalf(
			"late transport loss: observed=%+v err=%v",
			observed, err,
		)
	}
}

func TestHeldLifecycleUDPCompletionAfterLifetime(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	f.tcpCloseAt = time.Second
	f.udpUnavailableAt = 15 * time.Second
	f.udpWork = heldFlowMaxLifetime

	observed, err := f.run(
		t.Context(),
		heldFlowShutdown,
	)

	if observed != (heldFlowTransportObservation{}) ||
		!errors.Is(err, errHeldFlowLifetimeExceeded) ||
		len(f.udpAt) != 1 {
		t.Fatalf(
			"late UDP completion: observed=%+v err=%v",
			observed, err,
		)
	}
}

func TestHeldLifecycleReleaseDuringKeepalive(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	f.releaseAt = 16 * time.Second
	f.udpWork = 2 * time.Second

	observed, err := f.run(
		t.Context(),
		heldFlowRecovery,
	)

	if err != nil ||
		observed != (heldFlowTransportObservation{}) ||
		f.elapsed() != 17*time.Second ||
		len(f.udpAt) != 1 ||
		!f.releaseClosed {
		t.Fatalf(
			"release during keepalive: observed=%+v elapsed=%v err=%v",
			observed, f.elapsed(), err,
		)
	}
}

func TestHeldLifecycleExpiredParentDeadline(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	observed, err := f.run(ctx, heldFlowShutdown)

	if observed != (heldFlowTransportObservation{}) ||
		!errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, errHeldFlowLifetimeExceeded) ||
		f.polls != 0 ||
		f.waits != 0 ||
		len(f.udpAt) != 0 {
		t.Fatalf(
			"parent deadline: observed=%+v err=%v",
			observed, err,
		)
	}
}

func TestHeldLifecycleClockRegression(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	ops := f.operations()

	ops.pollTCP = func(
		_ context.Context,
		_ time.Duration,
	) (bool, error) {
		f.now = f.now.Add(-time.Second)

		return false, nil
	}

	observed, err := runHeldFlowLifecycleWith(
		t.Context(),
		heldFlowShutdown,
		nil,
		ops,
	)

	if observed != (heldFlowTransportObservation{}) ||
		!errors.Is(err, errHeldFlowLifecycleUnavailable) {
		t.Fatalf(
			"clock regression: observed=%+v err=%v",
			observed, err,
		)
	}
}

func TestHeldLifecycleOperationBoundedContext(t *testing.T) {
	f := newHeldLifecycleTestFixture(t)

	f.tcpCloseAt = time.Second
	f.udpUnavailableAt = 15 * time.Second

	ops := f.operations()

	check := func(ctx context.Context) {
		t.Helper()

		deadline, ok := ctx.Deadline()

		if !ok ||
			time.Until(deadline) > heldFlowMaxLifetime ||
			ctx.Err() != nil {
			t.Fatal("operation received unbounded context")
		}
	}

	ops.pollTCP = func(
		ctx context.Context,
		window time.Duration,
	) (bool, error) {
		check(ctx)

		return f.poll(ctx, window)
	}

	ops.observeUDP = func(ctx context.Context) (bool, error) {
		check(ctx)

		return f.observe(ctx)
	}

	ops.wait = func(
		ctx context.Context,
		duration time.Duration,
	) error {
		check(ctx)

		return f.wait(ctx, duration)
	}

	observed, err := runHeldFlowLifecycleWith(
		t.Context(),
		heldFlowShutdown,
		nil,
		ops,
	)

	if err != nil ||
		!observed.tcpClosed ||
		!observed.udpUnavailable {
		t.Fatalf(
			"bounded operations: observed=%+v err=%v",
			observed, err,
		)
	}
}

func TestHeldLifecycleNativeReleaseBinding(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	release := make(chan struct{})
	close(release)

	before := f.flow.Counters()

	observed, err := runHeldFlowLifecycle(
		t.Context(),
		f.flow,
		heldFlowRecovery,
		release,
	)

	if err != nil ||
		observed != (heldFlowTransportObservation{}) ||
		f.flow.Counters() != before {
		t.Fatalf(
			"native release: observed=%+v err=%v",
			observed, err,
		)
	}

	f.assertOwned()

	if err := f.flow.Close(); err != nil {
		t.Fatal(err)
	}

	if f.tcp.closes != 1 || f.udp.closes != 1 {
		t.Fatal("native lifecycle did not preserve ownership")
	}
}

func TestHeldLifecycleNativeInvalidOwnership(t *testing.T) {
	release := make(chan struct{})
	close(release)

	valid := newHeldObservationTestFixture(t)

	invalidCounters := newHeldObservationTestFixture(t)
	invalidCounters.flow.counters = receipt.Counters{}

	invalidCode := newHeldObservationTestFixture(t)
	invalidCode.flow.rcode = 16

	closed := newHeldObservationTestFixture(t)

	if err := closed.flow.Close(); err != nil {
		t.Fatal(err)
	}

	missingTCP := newHeldObservationTestFixture(t)
	missingTCP.flow.tcp = nil

	missingUDP := newHeldObservationTestFixture(t)
	missingUDP.flow.udp = nil

	for _, flow := range []*heldNetworkFlow{
		nil,
		{},
		closed.flow,
		invalidCounters.flow,
		invalidCode.flow,
		missingTCP.flow,
		missingUDP.flow,
	} {
		observed, err := runHeldFlowLifecycle(
			t.Context(),
			flow,
			heldFlowRecovery,
			release,
		)

		if observed != (heldFlowTransportObservation{}) ||
			!errors.Is(err, errHeldFlowLifecycleUnavailable) {
			t.Fatal("invalid native lifecycle ownership accepted")
		}
	}

	valid.assertOwned()
}
