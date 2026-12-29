package guest

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestGuestRecoveredPhaseExpiredDeadline(t *testing.T) {
	fixture := newGuestRecoveredPhaseTestFixture()

	ctx, cancel := context.WithTimeout(t.Context(), -time.Second)
	defer cancel()

	result, err := fixture.run(
		t,
		ctx,
		profile.ModeStandard,
	)

	if result != (receipt.Counters{}) ||
		!errors.Is(err, errGuestRecoveredPhase) ||
		!errors.Is(err, context.DeadlineExceeded) ||
		len(fixture.operations) != 0 {
		t.Fatalf("expired recovered phase deadline: %v", err)
	}
}

func TestGuestRecoveredPhaseParentContextBinding(t *testing.T) {
	fixture := newGuestRecoveredPhaseTestFixture()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	operations := fixture.bindings(t)

	local := operations.localConnectivity
	recovered := operations.recoveredProbes

	operations.localConnectivity = func(
		execution context.Context,
		settings networkprobe.LocalConnectivitySettings,
	) error {
		if execution != ctx {
			t.Fatal("local probe changed caller context")
		}

		return local(execution, settings)
	}

	operations.recoveredProbes = func(
		execution context.Context,
		settings networkprobe.ExternalProbeSettings,
		waitForRelease bool,
	) (receipt.Counters, error) {
		if execution != ctx {
			t.Fatal("external probe changed caller context")
		}

		return recovered(execution, settings, waitForRelease)
	}

	result, err := runGuestRecoveredPhaseWith(
		ctx,
		profile.ModeCapacity,
		fixture.local,
		fixture.external,
		operations,
	)

	if err != nil ||
		result != fixture.counters ||
		!fixture.waitForRelease ||
		!reflect.DeepEqual(
			fixture.operations,
			[]string{"local", "recovered"},
		) {
		t.Fatalf("parent context binding failed: %v", err)
	}
}

type guestRecoveredPhaseDeadlineContext struct {
	context.Context

	deadline time.Time
}

func (ctx *guestRecoveredPhaseDeadlineContext) Deadline() (time.Time, bool) {
	return ctx.deadline, true
}

func TestGuestRecoveredPhaseDelayedDeadlineNotification(t *testing.T) {
	fixture := newGuestRecoveredPhaseTestFixture()

	ctx := &guestRecoveredPhaseDeadlineContext{
		Context:  context.WithoutCancel(t.Context()),
		deadline: time.Now().Add(time.Minute),
	}

	operations := fixture.bindings(t)
	local := operations.localConnectivity

	operations.localConnectivity = func(
		execution context.Context,
		settings networkprobe.LocalConnectivitySettings,
	) error {
		if err := local(execution, settings); err != nil {
			return err
		}

		// Expire the deadline without delivering cancellation.
		ctx.deadline = time.Now().Add(-time.Second)

		return nil
	}

	result, err := runGuestRecoveredPhaseWith(
		ctx,
		profile.ModeStandard,
		fixture.local,
		fixture.external,
		operations,
	)

	if ctx.Err() != nil ||
		result != (receipt.Counters{}) ||
		!errors.Is(err, errGuestRecoveredPhase) ||
		!errors.Is(err, context.DeadlineExceeded) ||
		!reflect.DeepEqual(fixture.operations, []string{"local"}) {
		t.Fatalf("delayed deadline notification: %v", err)
	}
}

func TestGuestRecoveredPhaseSettingsIsolation(t *testing.T) {
	fixture := newGuestRecoveredPhaseTestFixture()

	beforeLocal := fixture.local
	beforeExternal := fixture.external

	operations := guestRecoveredPhaseOperations{
		localConnectivity: func(
			_ context.Context,
			settings networkprobe.LocalConnectivitySettings,
		) error {
			settings.Source = netip.MustParseAddr("192.0.2.99")

			if settings.Source == fixture.local.Source {
				t.Fatal("local settings mutation escaped copied value")
			}

			return fixture.step("local")
		},
		recoveredProbes: func(
			_ context.Context,
			settings networkprobe.ExternalProbeSettings,
			_ bool,
		) (receipt.Counters, error) {
			settings.TCPAllowed[0] =
				netip.MustParseAddrPort("192.0.2.99:9999")

			if settings.TCPAllowed[0] == fixture.external.TCPAllowed[0] {
				t.Fatal("external settings mutation escaped copied value")
			}

			return fixture.counters, fixture.step("recovered")
		},
	}

	result, err := runGuestRecoveredPhaseWith(
		t.Context(),
		profile.ModeStandard,
		fixture.local,
		fixture.external,
		operations,
	)

	if err != nil ||
		result != fixture.counters ||
		fixture.local != beforeLocal ||
		fixture.external != beforeExternal ||
		!reflect.DeepEqual(
			fixture.operations,
			[]string{"local", "recovered"},
		) {
		t.Fatalf("recovered settings ownership: %v", err)
	}
}

func TestGuestRecoveredPhaseNativeFailureOwnership(t *testing.T) {
	probes := newGuestRecoveredPhaseTestFixture()
	probes.failAt = "recovered"

	fixture := newGuestRecoveredPhasePreparedFixture(
		t,
		profile.ModeCapacity,
		probes,
	)

	service := fixture.prepared.service

	result, err := runNativeGuestRecoveredPhaseWith(
		t.Context(),
		fixture.prepared,
		probes.bindings(t),
	)

	if result != (receipt.Counters{}) ||
		!errors.Is(err, errGuestRecoveredPhase) ||
		!errors.Is(err, probes.failure) ||
		!reflect.DeepEqual(
			probes.operations,
			[]string{"local", "recovered"},
		) ||
		len(fixture.operations) != 0 ||
		fixture.prepared.service != service ||
		!service.owned ||
		service.closed {
		t.Fatalf("native failure ownership: %v", err)
	}
}

func TestGuestRecoveredPhaseNativeMissingContext(t *testing.T) {
	probes := newGuestRecoveredPhaseTestFixture()

	fixture := newGuestRecoveredPhasePreparedFixture(
		t,
		profile.ModeStandard,
		probes,
	)

	var missing context.Context

	result, err := runNativeGuestRecoveredPhase(
		missing,
		fixture.prepared,
	)

	if result != (receipt.Counters{}) ||
		!errors.Is(err, errInvalidGuestRecoveredPhase) ||
		len(fixture.operations) != 0 ||
		!fixture.prepared.service.owned {
		t.Fatalf("missing native recovered phase context: %v", err)
	}
}

func TestGuestRecoveredPhaseNativeMismatchedSource(t *testing.T) {
	probes := newGuestRecoveredPhaseTestFixture()

	fixture := newGuestRecoveredPhasePreparedFixture(
		t,
		profile.ModeStandard,
		probes,
	)

	fixture.prepared.external.Source =
		netip.MustParseAddr("192.0.2.3")

	result, err := runNativeGuestRecoveredPhaseWith(
		t.Context(),
		fixture.prepared,
		probes.bindings(t),
	)

	if result != (receipt.Counters{}) ||
		!errors.Is(err, errInvalidGuestRecoveredPhase) ||
		len(fixture.operations) != 0 ||
		len(probes.operations) != 0 ||
		!fixture.prepared.service.owned {
		t.Fatalf("mismatched prepared source identity: %v", err)
	}
}

func TestGuestRecoveredPhaseInvalidCountersCancellation(t *testing.T) {
	fixture := newGuestRecoveredPhaseTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	fixture.cancel = cancel
	fixture.cancelAt = "recovered"

	fixture.counters.ReceivedDatagrams = 0

	result, err := fixture.run(
		t,
		ctx,
		profile.ModeStandard,
	)

	if result != (receipt.Counters{}) ||
		!errors.Is(err, errGuestRecoveredPhase) ||
		!errors.Is(err, errInvalidGuestRecoveredCounters) ||
		!errors.Is(err, context.Canceled) ||
		!reflect.DeepEqual(
			fixture.operations,
			[]string{"local", "recovered"},
		) {
		t.Fatalf("invalid counters with cancellation: %v", err)
	}
}
