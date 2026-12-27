package networkprobe

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var errHeldFlowAPITestFailure = errors.New(
	"held flow API test operation failed",
)

type heldFlowAPITestFixture struct {
	t        *testing.T
	settings ExternalProbeSettings
	owned    *heldObservationTestFixture

	acquisitions int
	lifecycles   int

	acquireErr   error
	lifecycleErr error

	result *heldNetworkFlow

	mode    heldFlowLifecycleMode
	release chan struct{}

	observed heldFlowTransportObservation

	cancel context.CancelFunc
}

func newHeldFlowAPITestFixture(
	t *testing.T,
) *heldFlowAPITestFixture {
	t.Helper()

	owned := newHeldObservationTestFixture(t)

	return &heldFlowAPITestFixture{
		t: t,
		settings: newExternalPhaseTestFixture(
			t,
			externalProbeInitial,
			false,
		).settings,
		owned:   owned,
		result:  owned.flow,
		mode:    heldFlowShutdown,
		release: make(chan struct{}),
		observed: heldFlowTransportObservation{
			tcpClosed:      true,
			udpUnavailable: true,
		},
	}
}

func (f *heldFlowAPITestFixture) acquire(
	_ context.Context,
	source netip.Addr,
	tcpTarget netip.AddrPort,
	udpTarget netip.AddrPort,
	rcode uint8,
) (*heldNetworkFlow, error) {
	f.t.Helper()
	f.acquisitions++

	if source != f.settings.Source ||
		tcpTarget != f.settings.TCPAllowed[0] ||
		udpTarget != f.settings.UDPAllowed ||
		rcode != f.settings.DNSRCode {
		f.t.Fatal("incorrect public held flow acquisition binding")
	}

	if f.cancel != nil {
		f.cancel()
	}

	return f.result, f.acquireErr
}

func (f *heldFlowAPITestFixture) lifecycle(
	_ context.Context,
	flow *heldNetworkFlow,
	mode heldFlowLifecycleMode,
	release <-chan struct{},
) (heldFlowTransportObservation, error) {
	f.t.Helper()
	f.lifecycles++

	if flow != f.owned.flow ||
		mode != f.mode ||
		(mode == heldFlowShutdown && release != nil) ||
		(mode == heldFlowRecovery && release != f.release) {
		f.t.Fatal("incorrect public lifecycle binding")
	}

	if f.cancel != nil {
		f.cancel()
	}

	return f.observed, f.lifecycleErr
}

func (f *heldFlowAPITestFixture) open(
	ctx context.Context,
) (*HeldFlow, error) {
	return openHeldFlowWith(
		ctx,
		f.settings,
		f.acquire,
	)
}

func (f *heldFlowAPITestFixture) handle() *HeldFlow {
	return &HeldFlow{
		flow: f.owned.flow,
	}
}

func (f *heldFlowAPITestFixture) run(
	ctx context.Context,
	flow *HeldFlow,
) error {
	var release <-chan struct{}

	if f.mode == heldFlowRecovery {
		release = f.release
	}

	return flow.runLifecycleWith(
		ctx,
		f.mode,
		release,
		f.lifecycle,
	)
}

func TestHeldFlowAPIAcquisition(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	flow, err := f.open(t.Context())

	if err != nil ||
		flow == nil ||
		flow.flow != f.owned.flow ||
		flow.Counters() != f.owned.flow.Counters() ||
		f.acquisitions != 1 {
		t.Fatalf("public acquisition: flow=%v err=%v",
			flow, err)
	}

	f.owned.assertOwned()
}

func TestHeldFlowAPIInitialCounters(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	flow := f.handle()

	if flow.Counters() != f.owned.flow.Counters() ||
		!validSingleDNSExchange(flow.Counters()) {
		t.Fatal("initial public counters unavailable")
	}
}

func TestHeldFlowAPIAcquisitionFailure(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	f.result = nil
	f.acquireErr = errHeldFlowAPITestFailure

	flow, err := f.open(t.Context())

	if flow != nil ||
		!errors.Is(err, errHeldFlowAPITestFailure) ||
		f.acquisitions != 1 {
		t.Fatalf("acquisition failure: flow=%v err=%v",
			flow, err)
	}
}

func TestHeldFlowAPIInconsistentAcquisition(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	f.acquireErr = errHeldFlowAPITestFailure

	flow, err := f.open(t.Context())

	if flow != nil ||
		!errors.Is(err, errHeldFlowAPITestFailure) ||
		f.owned.tcp.closes != 1 ||
		f.owned.udp.closes != 1 {
		t.Fatalf("inconsistent acquisition: flow=%v err=%v",
			flow, err)
	}
}

func TestHeldFlowAPIMissingAcquiredFlow(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	f.result = nil

	flow, err := f.open(t.Context())

	if flow != nil ||
		!errors.Is(err, errHeldFlowAPIUnavailable) ||
		f.acquisitions != 1 {
		t.Fatalf("missing acquired flow: flow=%v err=%v",
			flow, err)
	}
}

func TestHeldFlowAPIInvalidInitialCounters(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	f.owned.flow.counters = receipt.Counters{}

	flow, err := f.open(t.Context())

	if flow != nil ||
		!errors.Is(err, errInvalidDNSCounters) ||
		f.owned.tcp.closes != 1 ||
		f.owned.udp.closes != 1 {
		t.Fatalf("invalid initial counters: flow=%v err=%v",
			flow, err)
	}
}

func TestHeldFlowAPIAcquisitionCancellation(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.cancel = cancel

	flow, err := f.open(ctx)

	if flow != nil ||
		!errors.Is(err, context.Canceled) ||
		f.owned.tcp.closes != 1 ||
		f.owned.udp.closes != 1 {
		t.Fatalf(
			"cancelled acquisition: flow=%v err=%v",
			flow, err,
		)
	}
}

func TestHeldFlowAPICancelledBeforeAcquisition(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	flow, err := f.open(ctx)

	if flow != nil ||
		!errors.Is(err, context.Canceled) ||
		f.acquisitions != 0 {
		t.Fatalf(
			"cancelled before acquisition: flow=%v err=%v",
			flow, err,
		)
	}
}

func TestHeldFlowAPIShutdownSuccess(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	flow := f.handle()

	err := f.run(t.Context(), flow)

	if err != nil ||
		!flow.lifecycleStarted ||
		f.lifecycles != 1 {
		t.Fatalf("shutdown lifecycle: err=%v", err)
	}

	f.owned.assertOwned()
}

func TestHeldFlowAPIIncompleteShutdown(t *testing.T) {
	for _, observed := range []heldFlowTransportObservation{
		{},
		{tcpClosed: true},
		{udpUnavailable: true},
	} {
		f := newHeldFlowAPITestFixture(t)

		f.observed = observed

		flow := f.handle()

		err := f.run(t.Context(), flow)

		if !errors.Is(err, errHeldFlowAPIUnavailable) ||
			!flow.lifecycleStarted ||
			f.lifecycles != 1 {
			t.Fatalf("incomplete shutdown: err=%v", err)
		}

		f.owned.assertOwned()
	}
}

func TestHeldFlowAPIRecoveryRelease(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	f.mode = heldFlowRecovery
	f.observed = heldFlowTransportObservation{}

	close(f.release)

	flow := f.handle()

	err := f.run(t.Context(), flow)

	if err != nil ||
		!flow.lifecycleStarted ||
		f.lifecycles != 1 {
		t.Fatalf("coordinated recovery release: err=%v", err)
	}

	f.owned.assertOwned()
}

func TestHeldFlowAPIRecoveryMissingRelease(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	f.mode = heldFlowRecovery

	flow := f.handle()

	err := f.run(t.Context(), flow)

	if !errors.Is(err, errHeldFlowAPIUnavailable) ||
		!flow.lifecycleStarted ||
		f.lifecycles != 1 {
		t.Fatalf("missing recovery release: err=%v", err)
	}

	f.owned.assertOwned()
}

func TestHeldFlowAPIRepeatedLifecycle(t *testing.T) {
	for _, failure := range []error{
		nil,
		errHeldFlowAPITestFailure,
	} {
		f := newHeldFlowAPITestFixture(t)

		f.lifecycleErr = failure

		flow := f.handle()

		first := f.run(t.Context(), flow)

		if !errors.Is(first, failure) {
			t.Fatalf("original lifecycle result: %v", first)
		}

		second := f.run(t.Context(), flow)

		if !errors.Is(second, errHeldFlowAPIUnavailable) ||
			f.lifecycles != 1 {
			t.Fatalf(
				"repeated lifecycle: calls=%d err=%v",
				f.lifecycles, second,
			)
		}
	}
}

func TestHeldFlowAPILifecycleFailure(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	f.lifecycleErr = errHeldFlowAPITestFailure

	flow := f.handle()

	err := f.run(t.Context(), flow)

	if !errors.Is(err, errHeldFlowAPITestFailure) ||
		!flow.lifecycleStarted ||
		f.lifecycles != 1 {
		t.Fatalf("lifecycle failure: err=%v", err)
	}

	f.owned.assertOwned()
}

func TestHeldFlowAPILifecycleCancellation(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.cancel = cancel

	flow := f.handle()

	err := f.run(ctx, flow)

	if !errors.Is(err, context.Canceled) ||
		!flow.lifecycleStarted ||
		f.lifecycles != 1 {
		t.Fatalf("cancelled lifecycle: err=%v", err)
	}

	f.owned.assertOwned()
}

func TestHeldFlowAPIClose(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	flow := f.handle()

	before := f.owned.flow.Counters()

	if err := flow.Close(); err != nil {
		t.Fatal(err)
	}

	if err := flow.Close(); err != nil {
		t.Fatal(err)
	}

	if f.owned.tcp.closes != 1 ||
		f.owned.udp.closes != 1 ||
		flow.Counters() != before {
		t.Fatal("public close violated ownership contract")
	}
}

func TestHeldFlowAPINativeRecoveryBinding(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	close(f.release)

	flow := f.handle()

	if err := flow.HoldForRecovery(
		t.Context(),
		f.release,
	); err != nil {
		t.Fatal(err)
	}

	if !flow.lifecycleStarted {
		t.Fatal("native recovery lifecycle was not consumed")
	}

	f.owned.assertOwned()
}

func TestHeldFlowAPIInvalidAcquisition(t *testing.T) {
	f := newHeldFlowAPITestFixture(t)

	flow, err := openHeldFlowWith(
		t.Context(),
		ExternalProbeSettings{},
		f.acquire,
	)

	if flow != nil ||
		err == nil ||
		f.acquisitions != 0 {
		t.Fatal("invalid held flow settings accepted")
	}

	flow, err = openHeldFlowWith(
		t.Context(),
		f.settings,
		nil,
	)

	if flow != nil || err == nil {
		t.Fatal("missing acquisition dependency accepted")
	}
}

func TestHeldFlowAPIInvalidHandle(t *testing.T) {
	for _, flow := range []*HeldFlow{
		nil,
		{},
	} {
		if flow.Counters() != (receipt.Counters{}) {
			t.Fatal("invalid handle exposed counters")
		}

		if err := flow.Close(); err == nil {
			t.Fatal("invalid handle released successfully")
		}

		if err := flow.ObserveShutdown(t.Context()); err == nil {
			t.Fatal("invalid shutdown handle accepted")
		}

		if err := flow.HoldForRecovery(
			t.Context(),
			make(chan struct{}),
		); err == nil {
			t.Fatal("invalid recovery handle accepted")
		}
	}
}
