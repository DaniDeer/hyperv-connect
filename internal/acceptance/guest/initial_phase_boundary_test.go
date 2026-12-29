package guest

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestGuestInitialPhaseExpiredDeadline(t *testing.T) {
	fixture := newGuestInitialPhaseTestFixture(t)

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	counters, err := runGuestInitialPhaseWith(
		ctx,
		profile.ModeStandard,
		fixture.local,
		fixture.external,
		fixture.operations(t, ctx),
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		!errors.Is(err, context.DeadlineExceeded) ||
		len(fixture.calls) != 0 {
		t.Fatalf(
			"expired phase executed: calls=%v counters=%+v err=%v",
			fixture.calls,
			counters,
			err,
		)
	}
}

func TestGuestInitialPhaseParentDeadlineOwnership(t *testing.T) {
	fixture := newGuestInitialPhaseTestFixture(t)
	fixture.waitRelease = true

	ctx, cancel := context.WithTimeout(
		t.Context(),
		10*time.Second,
	)
	defer cancel()

	counters, err := runGuestInitialPhaseWith(
		ctx,
		profile.ModeCapacity,
		fixture.local,
		fixture.external,
		fixture.operations(t, ctx),
	)

	if err != nil || counters != fixture.counters {
		t.Fatalf(
			"parent context phase: counters=%+v err=%v",
			counters,
			err,
		)
	}

	fixture.verifyCalls(
		t,
		guestInitialPhaseTestStages(profile.ModeCapacity),
	)

	if ctx.Err() != nil {
		t.Fatalf("caller context terminated: %v", ctx.Err())
	}
}

func TestGuestInitialPhaseCombinedCapacityFailure(t *testing.T) {
	fixture := newGuestInitialPhaseTestFixture(t)
	fixture.waitRelease = true

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	fixture.cancel = cancel
	fixture.cancelAt = "capacity"
	fixture.failAt = "capacity"

	counters, err := runGuestInitialPhaseWith(
		ctx,
		profile.ModeCapacity,
		fixture.local,
		fixture.external,
		fixture.operations(t, ctx),
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		!errors.Is(err, fixture.failure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf(
			"capacity failure lost: counters=%+v err=%v",
			counters,
			err,
		)
	}

	fixture.verifyCalls(
		t,
		guestInitialPhaseTestStages(profile.ModeCapacity),
	)
}

func TestGuestInitialPhaseCancellationWithInvalidCounters(t *testing.T) {
	fixture := newGuestInitialPhaseTestFixture(t)
	fixture.waitRelease = true
	fixture.counters = receipt.Counters{}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	fixture.cancel = cancel
	fixture.cancelAt = "initial"

	counters, err := runGuestInitialPhaseWith(
		ctx,
		profile.ModeCapacity,
		fixture.local,
		fixture.external,
		fixture.operations(t, ctx),
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		!errors.Is(err, context.Canceled) ||
		errors.Is(err, errInvalidGuestInitialCounters) {
		t.Fatalf(
			"cancelled counters classified as completed: counters=%+v err=%v",
			counters,
			err,
		)
	}

	fixture.verifyCalls(
		t,
		guestInitialPhaseTestStages(profile.ModeStandard),
	)
}

func TestGuestInitialPhaseStandardMismatchedSource(t *testing.T) {
	fixture := newGuestInitialPhaseTestFixture(t)

	fixture.external.Source = netip.MustParseAddr("192.168.127.3")

	if !fixture.local.Valid() || !fixture.external.Valid() {
		t.Fatal("invalid source mismatch fixture")
	}

	counters, err := runGuestInitialPhaseWith(
		t.Context(),
		profile.ModeStandard,
		fixture.local,
		fixture.external,
		fixture.operations(t, t.Context()),
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		len(fixture.calls) != 0 {
		t.Fatalf(
			"mismatched source accepted: calls=%v counters=%+v err=%v",
			fixture.calls,
			counters,
			err,
		)
	}
}

func TestGuestInitialPhaseNegativeReceivedBytes(t *testing.T) {
	fixture := newGuestInitialPhaseTestFixture(t)
	fixture.counters.ReceivedBytes = -1

	counters, err := runGuestInitialPhaseWith(
		t.Context(),
		profile.ModeStandard,
		fixture.local,
		fixture.external,
		fixture.operations(t, t.Context()),
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		!errors.Is(err, errInvalidGuestInitialCounters) {
		t.Fatalf(
			"negative receive count accepted: counters=%+v err=%v",
			counters,
			err,
		)
	}

	fixture.verifyCalls(
		t,
		guestInitialPhaseTestStages(profile.ModeStandard),
	)
}

func TestGuestInitialPhaseSettingsIsolation(t *testing.T) {
	fixture := newGuestInitialPhaseTestFixture(t)
	fixture.waitRelease = true

	expectedLocal := fixture.local
	expectedExternal := fixture.external

	operations := fixture.operations(t, t.Context())
	localConnectivity := operations.localConnectivity
	initialProbes := operations.initialProbes

	operations.localConnectivity = func(
		ctx context.Context,
		settings networkprobe.LocalConnectivitySettings,
	) error {
		err := localConnectivity(ctx, settings)

		settings.GatewayName = "modified.test"

		if settings == expectedLocal {
			t.Fatal("local mutation fixture ineffective")
		}

		return err
	}

	operations.initialProbes = func(
		ctx context.Context,
		settings networkprobe.ExternalProbeSettings,
		waitRelease bool,
	) (receipt.Counters, error) {
		counters, err := initialProbes(
			ctx,
			settings,
			waitRelease,
		)

		settings.TCPAllowed[0] = netip.MustParseAddrPort(
			"192.0.2.99:443",
		)

		if settings == expectedExternal {
			t.Fatal("external mutation fixture ineffective")
		}

		return counters, err
	}

	counters, err := runGuestInitialPhaseWith(
		t.Context(),
		profile.ModeCapacity,
		fixture.local,
		fixture.external,
		operations,
	)

	if err != nil ||
		counters != fixture.counters ||
		fixture.local != expectedLocal ||
		fixture.external != expectedExternal {
		t.Fatalf(
			"probe settings ownership violated: counters=%+v err=%v",
			counters,
			err,
		)
	}

	fixture.verifyCalls(
		t,
		guestInitialPhaseTestStages(profile.ModeCapacity),
	)
}

func TestGuestInitialPhaseFailureDiagnostics(t *testing.T) {
	tests := map[string]string{
		"start":     "start managed guest service",
		"readiness": "guest gateway readiness",
		"local":     "local guest connectivity",
		"initial":   "initial external probes",
		"capacity":  "capacity probes",
	}

	for stage, label := range tests {
		t.Run(stage, func(t *testing.T) {
			fixture := newGuestInitialPhaseTestFixture(t)
			fixture.waitRelease = true
			fixture.failAt = stage

			counters, err := runGuestInitialPhaseWith(
				t.Context(),
				profile.ModeCapacity,
				fixture.local,
				fixture.external,
				fixture.operations(t, t.Context()),
			)

			if counters != (receipt.Counters{}) ||
				!errors.Is(err, errGuestInitialPhase) ||
				!errors.Is(err, fixture.failure) ||
				!strings.Contains(err.Error(), label) {
				t.Fatalf(
					"missing stage diagnostics: counters=%+v err=%v",
					counters,
					err,
				)
			}
		})
	}
}

func TestGuestInitialPhaseProbeCancellationBoundary(t *testing.T) {
	fixture := newGuestInitialPhaseTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	counters, err := runGuestInitialPhaseProbes(
		ctx,
		profile.ModeStandard,
		fixture.local,
		fixture.external,
		fixture.operations(t, ctx),
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		!errors.Is(err, context.Canceled) ||
		len(fixture.calls) != 0 {
		t.Fatalf(
			"cancelled probe boundary executed: calls=%v err=%v",
			fixture.calls,
			err,
		)
	}
}
