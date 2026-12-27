package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestHeldFlowAPIInvalidLifecycleContract(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	flow := f.handle()

	cases := []struct {
		mode      heldFlowLifecycleMode
		release   <-chan struct{}
		lifecycle heldFlowAPILifecycle
	}{
		{
			mode:      0,
			lifecycle: f.lifecycle,
		},
		{
			mode:      heldFlowRecovery,
			lifecycle: f.lifecycle,
		},
		{
			mode:      heldFlowShutdown,
			release:   f.release,
			lifecycle: f.lifecycle,
		},
		{
			mode: heldFlowShutdown,
		},
	}

	for _, tc := range cases {
		err := flow.runLifecycleWith(
			t.Context(),
			tc.mode,
			tc.release,
			tc.lifecycle,
		)

		if !errors.Is(err, errHeldFlowAPIUnavailable) ||
			flow.lifecycleStarted ||
			f.lifecycles != 0 {
			t.Fatal("invalid contract consumed lifecycle")
		}
	}

	f.owned.assertOwned()
}

func TestHeldFlowAPILifecycleExpiredBeforeStart(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	flow := f.handle()

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	err := f.run(ctx, flow)

	if !errors.Is(err, context.DeadlineExceeded) ||
		flow.lifecycleStarted ||
		f.lifecycles != 0 {
		t.Fatal("expired context started lifecycle")
	}

	f.owned.assertOwned()
}

func TestHeldFlowAPIClosedLifecycle(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	flow := f.handle()

	if err := flow.Close(); err != nil {
		t.Fatal(err)
	}

	err := f.run(t.Context(), flow)

	if !errors.Is(err, errHeldFlowAPIUnavailable) ||
		flow.lifecycleStarted ||
		f.lifecycles != 0 ||
		f.owned.tcp.closes != 1 ||
		f.owned.udp.closes != 1 {
		t.Fatal("closed flow started lifecycle")
	}
}

func TestHeldFlowAPICombinedLifecycleFailure(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.cancel = cancel
	f.lifecycleErr = errHeldFlowAPITestFailure

	flow := f.handle()

	err := f.run(ctx, flow)

	if !errors.Is(err, context.Canceled) ||
		!errors.Is(err, errHeldFlowAPITestFailure) ||
		!flow.lifecycleStarted ||
		f.lifecycles != 1 {
		t.Fatalf("combined lifecycle failure: %v", err)
	}

	f.owned.assertOwned()
}

func TestHeldFlowAPIInvalidAcquiredOwnership(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	f.owned.flow.rcode = 16

	flow, err := f.open(t.Context())

	if flow != nil ||
		!errors.Is(err, errHeldFlowAPIUnavailable) ||
		f.owned.tcp.closes != 1 ||
		f.owned.udp.closes != 1 {
		t.Fatalf("invalid acquired ownership: flow=%v err=%v",
			flow, err)
	}
}

func TestHeldFlowAPINativeInvalidAcquisition(t *testing.T) {
	flow, err := OpenHeldFlow(
		t.Context(),
		ExternalProbeSettings{},
	)

	if flow != nil ||
		!errors.Is(err, errHeldFlowAPIUnavailable) {
		t.Fatalf("invalid native acquisition: flow=%v err=%v",
			flow, err)
	}
}

func TestHeldFlowAPINativeCancelledAcquisition(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	flow, err := OpenHeldFlow(
		ctx,
		f.settings,
	)

	if flow != nil ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled native acquisition: flow=%v err=%v",
			flow, err)
	}
}

func TestHeldFlowAPINativeCancelledShutdown(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	flow := f.handle()

	err := flow.ObserveShutdown(ctx)

	if !errors.Is(err, context.Canceled) ||
		flow.lifecycleStarted {
		t.Fatalf("cancelled native shutdown: %v", err)
	}

	f.owned.assertOwned()
}

func TestHeldFlowAPINativeOwnershipLifecycle(t *testing.T) {
	listener := newExternalPhaseTestTCPListener(t)
	udp := newUDPProbeListener(t)

	f := newHeldFlowAPITestFixture(t)

	settings := f.settings

	settings.Source = netip.MustParseAddr("127.0.0.1")

	settings.TCPAllowed[0] = listener.Addr().(*net.TCPAddr).
		AddrPort()

	settings.UDPAllowed = netip.MustParseAddrPort(
		udp.LocalAddr().String(),
	)

	result := make(chan udpNativeFlowTestResult, 1)

	go func() {
		counters, err := serveUDPFlowTest(udp, 1)

		result <- udpNativeFlowTestResult{
			counters: counters,
			err:      err,
		}
	}()

	ctx, cancel := context.WithTimeout(
		t.Context(),
		2*time.Second,
	)
	defer cancel()

	flow, err := OpenHeldFlow(ctx, settings)

	if err != nil || flow == nil {
		t.Fatalf("native acquisition: flow=%v err=%v",
			flow, err)
	}

	closeProbeTestResource(t, flow)

	counters := flow.Counters()

	if !validSingleDNSExchange(counters) {
		t.Fatalf("invalid native initial counters: %+v",
			counters)
	}

	peer, err := listener.AcceptTCP()

	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, peer)

	select {
	case observed := <-result:
		if observed.err != nil ||
			observed.counters != counters {
			t.Fatalf(
				"native counter correlation: observed=%+v actual=%+v",
				observed, counters,
			)
		}

	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	release := make(chan struct{})
	close(release)

	if err := flow.HoldForRecovery(
		ctx,
		release,
	); err != nil {
		t.Fatal(err)
	}

	if err := flow.Close(); err != nil {
		t.Fatal(err)
	}

	if flow.Counters() != counters {
		t.Fatal("native release changed DNS counters")
	}

	if err := flow.ObserveShutdown(ctx); !errors.Is(
		err, errHeldFlowAPIUnavailable,
	) {
		t.Fatalf("released flow reused: %v", err)
	}
}
