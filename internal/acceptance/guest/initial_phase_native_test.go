package guest

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

type guestNativeInitialPhaseTestFixture struct {
	prepared     guestPreflight
	phase        *guestInitialPhaseTestFixture
	withoutClaim bool
}

func newGuestNativeInitialPhaseTestFixture(
	t *testing.T,
	mode profile.Mode,
) *guestNativeInitialPhaseTestFixture {
	t.Helper()

	preflight := newGuestNativePreflightTestFixture(t)

	native, err := prepareNativeGuestPreflightWith(
		t.Context(),
		mode,
		preflight.base.settings,
		preflight.streams,
		preflight.operations(),
	)
	if err != nil {
		t.Fatalf("invalid prepared resource fixture: %v", err)
	}

	prepared := native.prepared

	if prepared.service == nil ||
		prepared.service.owned ||
		prepared.service.closed ||
		prepared.mode != mode ||
		prepared.reportDirectory == "" {
		t.Fatal("invalid prepared ownership fixture")
	}

	phase := newGuestInitialPhaseTestFixture(t)
	phase.local = prepared.local
	phase.external = prepared.external
	phase.waitRelease = mode == profile.ModeCapacity

	return &guestNativeInitialPhaseTestFixture{
		prepared: prepared,
		phase:    phase,
	}
}

func (fixture *guestNativeInitialPhaseTestFixture) operations(
	t *testing.T,
	expected context.Context,
) guestNativeInitialPhaseOperations {
	t.Helper()

	phase := fixture.phase.operations(t, expected)

	return guestNativeInitialPhaseOperations{
		startService: func(
			ctx context.Context,
			service *guestServiceLifecycle,
		) error {
			if service != fixture.prepared.service ||
				service.owned ||
				service.closed {
				t.Fatal("invalid service start binding")
			}

			if !fixture.withoutClaim {
				service.owned = true
			}

			return phase.startService(ctx)
		},
		waitReady: func(
			ctx context.Context,
			network profile.GuestNetworkProfile,
			service *guestServiceLifecycle,
		) error {
			if service != fixture.prepared.service ||
				!service.owned ||
				service.closed {
				t.Fatal("invalid service readiness ownership")
			}

			if network != fixture.prepared.network {
				t.Fatalf("network settings changed: %+v", network)
			}

			return phase.waitReady(ctx)
		},
		localConnectivity: phase.localConnectivity,
		initialProbes:     phase.initialProbes,
		capacityProbes:    phase.capacityProbes,
	}
}

func (fixture *guestNativeInitialPhaseTestFixture) verifyOwnership(
	t *testing.T,
	expected bool,
) {
	t.Helper()

	service := fixture.prepared.service

	if service == nil ||
		service.owned != expected ||
		service.closed {
		t.Fatalf(
			"unexpected service ownership: service=%+v expected=%v",
			service,
			expected,
		)
	}
}

func TestGuestNativeInitialPhaseStandardBinding(t *testing.T) {
	fixture := newGuestNativeInitialPhaseTestFixture(
		t,
		profile.ModeStandard,
	)

	counters, err := runNativeGuestInitialPhaseWith(
		t.Context(),
		fixture.prepared,
		fixture.operations(t, t.Context()),
	)

	if err != nil || counters != fixture.phase.counters {
		t.Fatalf(
			"standard native binding: counters=%+v err=%v",
			counters,
			err,
		)
	}

	fixture.phase.verifyCalls(
		t,
		guestInitialPhaseTestStages(profile.ModeStandard),
	)

	fixture.verifyOwnership(t, true)
}

func TestGuestNativeInitialPhaseCapacityBinding(t *testing.T) {
	fixture := newGuestNativeInitialPhaseTestFixture(
		t,
		profile.ModeCapacity,
	)

	counters, err := runNativeGuestInitialPhaseWith(
		t.Context(),
		fixture.prepared,
		fixture.operations(t, t.Context()),
	)

	if err != nil || counters != fixture.phase.counters {
		t.Fatalf(
			"capacity native binding: counters=%+v err=%v",
			counters,
			err,
		)
	}

	fixture.phase.verifyCalls(
		t,
		guestInitialPhaseTestStages(profile.ModeCapacity),
	)

	fixture.verifyOwnership(t, true)
}

func TestGuestNativeInitialPhaseStageFailures(t *testing.T) {
	stages := guestInitialPhaseTestStages(profile.ModeCapacity)

	for index, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			fixture := newGuestNativeInitialPhaseTestFixture(
				t,
				profile.ModeCapacity,
			)

			fixture.phase.failAt = stage

			counters, err := runNativeGuestInitialPhaseWith(
				t.Context(),
				fixture.prepared,
				fixture.operations(t, t.Context()),
			)

			if counters != (receipt.Counters{}) ||
				!errors.Is(err, errGuestInitialPhase) ||
				!errors.Is(err, fixture.phase.failure) {
				t.Fatalf(
					"native phase failure lost: counters=%+v err=%v",
					counters,
					err,
				)
			}

			fixture.phase.verifyCalls(t, stages[:index+1])
			fixture.verifyOwnership(t, true)
		})
	}
}

func TestGuestNativeInitialPhaseStageCancellation(t *testing.T) {
	stages := guestInitialPhaseTestStages(profile.ModeCapacity)

	for index, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			fixture := newGuestNativeInitialPhaseTestFixture(
				t,
				profile.ModeCapacity,
			)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			fixture.phase.cancel = cancel
			fixture.phase.cancelAt = stage

			counters, err := runNativeGuestInitialPhaseWith(
				ctx,
				fixture.prepared,
				fixture.operations(t, ctx),
			)

			if counters != (receipt.Counters{}) ||
				!errors.Is(err, errGuestInitialPhase) ||
				!errors.Is(err, context.Canceled) {
				t.Fatalf(
					"native cancellation lost: counters=%+v err=%v",
					counters,
					err,
				)
			}

			fixture.phase.verifyCalls(t, stages[:index+1])
			fixture.verifyOwnership(t, true)
		})
	}
}

func TestGuestNativeInitialPhaseCombinedFailure(t *testing.T) {
	fixture := newGuestNativeInitialPhaseTestFixture(
		t,
		profile.ModeCapacity,
	)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	fixture.phase.failAt = "start"
	fixture.phase.cancelAt = "start"
	fixture.phase.cancel = cancel

	counters, err := runNativeGuestInitialPhaseWith(
		ctx,
		fixture.prepared,
		fixture.operations(t, ctx),
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		!errors.Is(err, fixture.phase.failure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf(
			"combined native failure lost: counters=%+v err=%v",
			counters,
			err,
		)
	}

	fixture.phase.verifyCalls(t, []string{"start"})
	fixture.verifyOwnership(t, true)
}

func TestGuestNativeInitialPhaseMissingOwnership(t *testing.T) {
	fixture := newGuestNativeInitialPhaseTestFixture(
		t,
		profile.ModeStandard,
	)

	fixture.withoutClaim = true

	counters, err := runNativeGuestInitialPhaseWith(
		t.Context(),
		fixture.prepared,
		fixture.operations(t, t.Context()),
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) {
		t.Fatalf(
			"unclaimed service accepted: counters=%+v err=%v",
			counters,
			err,
		)
	}

	fixture.phase.verifyCalls(t, []string{"start"})
	fixture.verifyOwnership(t, false)
}

func TestGuestNativeInitialPhaseCancelledBeforeStart(t *testing.T) {
	fixture := newGuestNativeInitialPhaseTestFixture(
		t,
		profile.ModeStandard,
	)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	counters, err := runNativeGuestInitialPhaseWith(
		ctx,
		fixture.prepared,
		fixture.operations(t, ctx),
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		!errors.Is(err, context.Canceled) ||
		len(fixture.phase.calls) != 0 {
		t.Fatalf(
			"cancelled native phase executed: calls=%v err=%v",
			fixture.phase.calls,
			err,
		)
	}

	fixture.verifyOwnership(t, false)
}

func TestGuestNativeInitialPhaseNativeCancelled(t *testing.T) {
	fixture := newGuestNativeInitialPhaseTestFixture(
		t,
		profile.ModeStandard,
	)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	counters, err := runNativeGuestInitialPhase(
		ctx,
		fixture.prepared,
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf(
			"native wrapper cancellation lost: counters=%+v err=%v",
			counters,
			err,
		)
	}

	fixture.verifyOwnership(t, false)
}

func TestGuestNativeInitialPhaseInvalidOwnership(t *testing.T) {
	tests := map[string]func(*guestPreflight){
		"missing": func(prepared *guestPreflight) {
			prepared.service = nil
		},
		"closed": func(prepared *guestPreflight) {
			prepared.service.closed = true
		},
		"owned": func(prepared *guestPreflight) {
			prepared.service.owned = true
		},
		"invalid": func(prepared *guestPreflight) {
			prepared.service = &guestServiceLifecycle{}
		},
	}

	for name, invalidate := range tests {
		t.Run(name, func(t *testing.T) {
			fixture := newGuestNativeInitialPhaseTestFixture(
				t,
				profile.ModeStandard,
			)

			prepared := fixture.prepared
			invalidate(&prepared)

			counters, err := runNativeGuestInitialPhaseWith(
				t.Context(),
				prepared,
				fixture.operations(t, t.Context()),
			)

			if counters != (receipt.Counters{}) ||
				!errors.Is(err, errGuestInitialPhase) ||
				len(fixture.phase.calls) != 0 {
				t.Fatalf(
					"invalid ownership accepted: calls=%v err=%v",
					fixture.phase.calls,
					err,
				)
			}
		})
	}
}

func TestGuestNativeInitialPhaseInvalidPreparedSettings(t *testing.T) {
	tests := map[string]func(*guestPreflight){
		"mode": func(prepared *guestPreflight) {
			prepared.mode = profile.Mode("invalid")
		},
		"local": func(prepared *guestPreflight) {
			prepared.local = networkprobe.LocalConnectivitySettings{}
		},
		"external": func(prepared *guestPreflight) {
			prepared.external = networkprobe.ExternalProbeSettings{}
		},
		"source": func(prepared *guestPreflight) {
			prepared.external.Source = netip.MustParseAddr(
				"192.0.2.99",
			)
		},
		"network": func(prepared *guestPreflight) {
			prepared.network = profile.GuestNetworkProfile{}
		},
		"network-source": func(prepared *guestPreflight) {
			prepared.network.Address = netip.MustParsePrefix(
				"192.0.2.99/24",
			)
		},
		"network-gateway": func(prepared *guestPreflight) {
			prepared.network.Gateway.Address = netip.MustParseAddr(
				"192.0.2.98",
			)
		},
		"network-gateway-name": func(prepared *guestPreflight) {
			prepared.network.Gateway.Name = "different.test"
		},
		"missing-report-identity": func(prepared *guestPreflight) {
			prepared.reportDirectory = ""
		},
	}

	for name, invalidate := range tests {
		t.Run(name, func(t *testing.T) {
			fixture := newGuestNativeInitialPhaseTestFixture(
				t,
				profile.ModeStandard,
			)

			prepared := fixture.prepared
			invalidate(&prepared)

			counters, err := runNativeGuestInitialPhaseWith(
				t.Context(),
				prepared,
				fixture.operations(t, t.Context()),
			)

			if counters != (receipt.Counters{}) ||
				!errors.Is(err, errGuestInitialPhase) ||
				len(fixture.phase.calls) != 0 {
				t.Fatalf(
					"invalid prepared settings accepted: calls=%v err=%v",
					fixture.phase.calls,
					err,
				)
			}

			fixture.verifyOwnership(t, false)
		})
	}
}

func TestGuestNativeInitialPhaseInvalidDependencies(t *testing.T) {
	tests := map[string]func(*guestNativeInitialPhaseOperations){
		"start": func(ops *guestNativeInitialPhaseOperations) {
			ops.startService = nil
		},
		"readiness": func(ops *guestNativeInitialPhaseOperations) {
			ops.waitReady = nil
		},
		"local": func(ops *guestNativeInitialPhaseOperations) {
			ops.localConnectivity = nil
		},
		"initial": func(ops *guestNativeInitialPhaseOperations) {
			ops.initialProbes = nil
		},
		"capacity": func(ops *guestNativeInitialPhaseOperations) {
			ops.capacityProbes = nil
		},
	}

	for name, invalidate := range tests {
		t.Run(name, func(t *testing.T) {
			fixture := newGuestNativeInitialPhaseTestFixture(
				t,
				profile.ModeStandard,
			)

			operations := fixture.operations(t, t.Context())
			invalidate(&operations)

			counters, err := runNativeGuestInitialPhaseWith(
				t.Context(),
				fixture.prepared,
				operations,
			)

			if counters != (receipt.Counters{}) ||
				!errors.Is(err, errGuestInitialPhase) ||
				len(fixture.phase.calls) != 0 {
				t.Fatalf(
					"invalid native dependencies accepted: calls=%v err=%v",
					fixture.phase.calls,
					err,
				)
			}

			fixture.verifyOwnership(t, false)
		})
	}
}

func TestGuestNativeInitialPhaseNativeInvalid(t *testing.T) {
	counters, err := runNativeGuestInitialPhase(
		t.Context(),
		guestPreflight{},
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) {
		t.Fatalf(
			"invalid native phase accepted: counters=%+v err=%v",
			counters,
			err,
		)
	}
}

func TestGuestNativeInitialPhaseMissingContext(t *testing.T) {
	fixture := newGuestNativeInitialPhaseTestFixture(
		t,
		profile.ModeStandard,
	)

	var missing context.Context

	counters, err := runNativeGuestInitialPhaseWith(
		missing,
		fixture.prepared,
		fixture.operations(t, t.Context()),
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		len(fixture.phase.calls) != 0 {
		t.Fatalf(
			"missing native context accepted: calls=%v err=%v",
			fixture.phase.calls,
			err,
		)
	}

	fixture.verifyOwnership(t, false)
}
