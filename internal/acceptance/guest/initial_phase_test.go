package guest

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

type guestInitialPhaseTestFixture struct {
	local       networkprobe.LocalConnectivitySettings
	external    networkprobe.ExternalProbeSettings
	counters    receipt.Counters
	calls       []string
	failAt      string
	cancelAt    string
	failure     error
	cancel      context.CancelFunc
	waitRelease bool
}

func newGuestInitialPhaseTestFixture(
	t *testing.T,
) *guestInitialPhaseTestFixture {
	t.Helper()

	source := netip.MustParseAddr("192.168.127.2")

	fixture := &guestInitialPhaseTestFixture{
		local: networkprobe.LocalConnectivitySettings{
			Source:      source,
			Gateway:     netip.MustParseAddr("192.168.127.1"),
			GatewayName: "gateway.hyperv-connect.test",
			DNSName:     "example.test",
			DNSAddress:  netip.MustParseAddr("192.0.2.20"),
		},
		external: networkprobe.ExternalProbeSettings{
			Source: source,
			TCPAllowed: [2]netip.AddrPort{
				netip.MustParseAddrPort("192.0.2.10:443"),
				netip.MustParseAddrPort("192.0.2.11:443"),
			},
			TCPDenied:  netip.MustParseAddrPort("192.0.2.12:443"),
			UDPEcho:    netip.MustParseAddrPort("192.0.2.13:9000"),
			UDPAllowed: netip.MustParseAddrPort("192.0.2.14:53"),
			UDPDenied:  netip.MustParseAddrPort("192.0.2.15:53"),
			DNSRCode:   3,
		},
		counters: receipt.Counters{
			SentDatagrams:     4,
			ReceivedDatagrams: 4,
			SentBytes:         132,
			ReceivedBytes:     164,
		},
		failure: errors.New("injected initial phase failure"),
	}

	if !fixture.local.Valid() || !fixture.external.Valid() {
		t.Fatal("invalid qualified probe settings fixture")
	}

	return fixture
}

func guestInitialPhaseTestStages(mode profile.Mode) []string {
	stages := []string{
		"start",
		"readiness",
		"local",
		"initial",
	}

	if mode == profile.ModeCapacity {
		stages = append(stages, "capacity")
	}

	return stages
}

func (fixture *guestInitialPhaseTestFixture) record(
	stage string,
) error {
	fixture.calls = append(fixture.calls, stage)

	if fixture.cancelAt == stage && fixture.cancel != nil {
		fixture.cancel()
	}

	if fixture.failAt == stage {
		return fixture.failure
	}

	return nil
}

func (fixture *guestInitialPhaseTestFixture) operations(
	t *testing.T,
	expected context.Context,
) guestInitialPhaseOperations {
	t.Helper()

	record := func(ctx context.Context, stage string) error {
		t.Helper()

		if ctx != expected {
			t.Fatalf("unexpected execution context at %s", stage)
		}

		return fixture.record(stage)
	}

	return guestInitialPhaseOperations{
		startService: func(ctx context.Context) error {
			return record(ctx, "start")
		},
		waitReady: func(ctx context.Context) error {
			return record(ctx, "readiness")
		},
		localConnectivity: func(
			ctx context.Context,
			settings networkprobe.LocalConnectivitySettings,
		) error {
			if settings != fixture.local {
				t.Fatalf("local settings changed: %+v", settings)
			}

			return record(ctx, "local")
		},
		initialProbes: func(
			ctx context.Context,
			settings networkprobe.ExternalProbeSettings,
			waitRelease bool,
		) (receipt.Counters, error) {
			if settings != fixture.external {
				t.Fatalf("external settings changed: %+v", settings)
			}

			if waitRelease != fixture.waitRelease {
				t.Fatalf("unexpected release retry: %v", waitRelease)
			}

			return fixture.counters, record(ctx, "initial")
		},
		capacityProbes: func(
			ctx context.Context,
			external networkprobe.ExternalProbeSettings,
			local networkprobe.LocalConnectivitySettings,
		) error {
			if external != fixture.external || local != fixture.local {
				t.Fatal("capacity settings changed")
			}

			return record(ctx, "capacity")
		},
	}
}

func (fixture *guestInitialPhaseTestFixture) verifyCalls(
	t *testing.T,
	expected []string,
) {
	t.Helper()

	if !reflect.DeepEqual(fixture.calls, expected) {
		t.Fatalf(
			"unexpected initial phase sequence: got=%v want=%v",
			fixture.calls,
			expected,
		)
	}
}

func TestGuestInitialPhaseStandardSequence(t *testing.T) {
	fixture := newGuestInitialPhaseTestFixture(t)

	counters, err := runGuestInitialPhaseWith(
		t.Context(),
		profile.ModeStandard,
		fixture.local,
		fixture.external,
		fixture.operations(t, t.Context()),
	)

	if err != nil || counters != fixture.counters {
		t.Fatalf("standard phase: counters=%+v err=%v", counters, err)
	}

	fixture.verifyCalls(
		t,
		guestInitialPhaseTestStages(profile.ModeStandard),
	)
}

func TestGuestInitialPhaseCapacitySequence(t *testing.T) {
	fixture := newGuestInitialPhaseTestFixture(t)
	fixture.waitRelease = true

	counters, err := runGuestInitialPhaseWith(
		t.Context(),
		profile.ModeCapacity,
		fixture.local,
		fixture.external,
		fixture.operations(t, t.Context()),
	)

	if err != nil || counters != fixture.counters {
		t.Fatalf("capacity phase: counters=%+v err=%v", counters, err)
	}

	fixture.verifyCalls(
		t,
		guestInitialPhaseTestStages(profile.ModeCapacity),
	)
}

func TestGuestInitialPhaseStageFailures(t *testing.T) {
	for _, mode := range []profile.Mode{
		profile.ModeStandard,
		profile.ModeCapacity,
	} {
		stages := guestInitialPhaseTestStages(mode)

		for index, stage := range stages {
			t.Run(string(mode)+"/"+stage, func(t *testing.T) {
				fixture := newGuestInitialPhaseTestFixture(t)
				fixture.waitRelease = mode == profile.ModeCapacity
				fixture.failAt = stage

				counters, err := runGuestInitialPhaseWith(
					t.Context(),
					mode,
					fixture.local,
					fixture.external,
					fixture.operations(t, t.Context()),
				)

				if counters != (receipt.Counters{}) ||
					!errors.Is(err, errGuestInitialPhase) ||
					!errors.Is(err, fixture.failure) {
					t.Fatalf(
						"stage failure lost: counters=%+v err=%v",
						counters,
						err,
					)
				}

				fixture.verifyCalls(t, stages[:index+1])
			})
		}
	}
}

func TestGuestInitialPhaseStageCancellation(t *testing.T) {
	for _, mode := range []profile.Mode{
		profile.ModeStandard,
		profile.ModeCapacity,
	} {
		stages := guestInitialPhaseTestStages(mode)

		for index, stage := range stages {
			t.Run(string(mode)+"/"+stage, func(t *testing.T) {
				fixture := newGuestInitialPhaseTestFixture(t)
				fixture.waitRelease = mode == profile.ModeCapacity

				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				fixture.cancel = cancel
				fixture.cancelAt = stage

				counters, err := runGuestInitialPhaseWith(
					ctx,
					mode,
					fixture.local,
					fixture.external,
					fixture.operations(t, ctx),
				)

				if counters != (receipt.Counters{}) ||
					!errors.Is(err, errGuestInitialPhase) ||
					!errors.Is(err, context.Canceled) {
					t.Fatalf(
						"stage cancellation lost: counters=%+v err=%v",
						counters,
						err,
					)
				}

				fixture.verifyCalls(t, stages[:index+1])
			})
		}
	}
}

func TestGuestInitialPhaseCombinedFailure(t *testing.T) {
	fixture := newGuestInitialPhaseTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	fixture.cancel = cancel
	fixture.cancelAt = "initial"
	fixture.failAt = "initial"

	counters, err := runGuestInitialPhaseWith(
		ctx,
		profile.ModeStandard,
		fixture.local,
		fixture.external,
		fixture.operations(t, ctx),
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		!errors.Is(err, fixture.failure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf(
			"combined failure lost: counters=%+v err=%v",
			counters,
			err,
		)
	}

	fixture.verifyCalls(
		t,
		guestInitialPhaseTestStages(profile.ModeStandard),
	)
}

func TestGuestInitialPhaseCancelledBeforeStart(t *testing.T) {
	fixture := newGuestInitialPhaseTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	counters, err := runGuestInitialPhaseWith(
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
			"cancelled phase executed: calls=%v counters=%+v err=%v",
			fixture.calls,
			counters,
			err,
		)
	}
}

func TestGuestInitialPhaseInvalidCounters(t *testing.T) {
	tests := map[string]receipt.Counters{
		"zero": {},
		"partial": {
			SentDatagrams:     3,
			ReceivedDatagrams: 3,
			SentBytes:         100,
			ReceivedBytes:     120,
		},
		"excess": {
			SentDatagrams:     5,
			ReceivedDatagrams: 5,
			SentBytes:         150,
			ReceivedBytes:     180,
		},
		"unbalanced": {
			SentDatagrams:     4,
			ReceivedDatagrams: 3,
			SentBytes:         132,
			ReceivedBytes:     120,
		},
		"missing-sent-bytes": {
			SentDatagrams:     4,
			ReceivedDatagrams: 4,
			ReceivedBytes:     164,
		},
		"missing-received-bytes": {
			SentDatagrams:     4,
			ReceivedDatagrams: 4,
			SentBytes:         132,
		},
		"negative-bytes": {
			SentDatagrams:     4,
			ReceivedDatagrams: 4,
			SentBytes:         -1,
			ReceivedBytes:     164,
		},
	}

	for name, invalid := range tests {
		t.Run(name, func(t *testing.T) {
			fixture := newGuestInitialPhaseTestFixture(t)
			fixture.waitRelease = true
			fixture.counters = invalid

			counters, err := runGuestInitialPhaseWith(
				t.Context(),
				profile.ModeCapacity,
				fixture.local,
				fixture.external,
				fixture.operations(t, t.Context()),
			)

			if counters != (receipt.Counters{}) ||
				!errors.Is(err, errGuestInitialPhase) ||
				!errors.Is(err, errInvalidGuestInitialCounters) {
				t.Fatalf(
					"invalid counters accepted: counters=%+v err=%v",
					counters,
					err,
				)
			}

			fixture.verifyCalls(
				t,
				guestInitialPhaseTestStages(profile.ModeStandard),
			)
		})
	}
}

func TestGuestInitialPhaseZeroDNSCode(t *testing.T) {
	fixture := newGuestInitialPhaseTestFixture(t)
	fixture.external.DNSRCode = 0

	counters, err := runGuestInitialPhaseWith(
		t.Context(),
		profile.ModeStandard,
		fixture.local,
		fixture.external,
		fixture.operations(t, t.Context()),
	)

	if err != nil || counters != fixture.counters {
		t.Fatalf("zero DNS code rejected: counters=%+v err=%v", counters, err)
	}

	fixture.verifyCalls(
		t,
		guestInitialPhaseTestStages(profile.ModeStandard),
	)
}

func TestGuestInitialPhaseInvalidSettings(t *testing.T) {
	tests := []struct {
		name   string
		mode   profile.Mode
		change func(*guestInitialPhaseTestFixture)
	}{
		{
			name:   "invalid-mode",
			mode:   profile.Mode("invalid"),
			change: func(*guestInitialPhaseTestFixture) {},
		},
		{
			name: "invalid-local",
			mode: profile.ModeStandard,
			change: func(fixture *guestInitialPhaseTestFixture) {
				fixture.local.GatewayName = ""
			},
		},
		{
			name: "invalid-external",
			mode: profile.ModeStandard,
			change: func(fixture *guestInitialPhaseTestFixture) {
				fixture.external.DNSRCode = 16
			},
		},
		{
			name: "mismatched-source",
			mode: profile.ModeCapacity,
			change: func(fixture *guestInitialPhaseTestFixture) {
				fixture.external.Source = netip.MustParseAddr(
					"192.168.127.3",
				)
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newGuestInitialPhaseTestFixture(t)
			test.change(fixture)

			counters, err := runGuestInitialPhaseWith(
				t.Context(),
				test.mode,
				fixture.local,
				fixture.external,
				fixture.operations(t, t.Context()),
			)

			if counters != (receipt.Counters{}) ||
				!errors.Is(err, errGuestInitialPhase) ||
				len(fixture.calls) != 0 {
				t.Fatalf(
					"invalid settings accepted: calls=%v err=%v",
					fixture.calls,
					err,
				)
			}
		})
	}
}

func TestGuestInitialPhaseInvalidDependencies(t *testing.T) {
	tests := map[string]func(*guestInitialPhaseOperations){
		"start": func(ops *guestInitialPhaseOperations) {
			ops.startService = nil
		},
		"readiness": func(ops *guestInitialPhaseOperations) {
			ops.waitReady = nil
		},
		"local": func(ops *guestInitialPhaseOperations) {
			ops.localConnectivity = nil
		},
		"initial": func(ops *guestInitialPhaseOperations) {
			ops.initialProbes = nil
		},
		"capacity": func(ops *guestInitialPhaseOperations) {
			ops.capacityProbes = nil
		},
	}

	for name, invalidate := range tests {
		t.Run(name, func(t *testing.T) {
			for _, mode := range []profile.Mode{
				profile.ModeStandard,
				profile.ModeCapacity,
			} {
				fixture := newGuestInitialPhaseTestFixture(t)
				operations := fixture.operations(t, t.Context())

				invalidate(&operations)

				counters, err := runGuestInitialPhaseWith(
					t.Context(),
					mode,
					fixture.local,
					fixture.external,
					operations,
				)

				if counters != (receipt.Counters{}) ||
					!errors.Is(err, errGuestInitialPhase) ||
					len(fixture.calls) != 0 {
					t.Fatalf(
						"invalid dependency accepted: mode=%s calls=%v err=%v",
						mode,
						fixture.calls,
						err,
					)
				}
			}
		})
	}
}

func TestGuestInitialPhaseMissingContext(t *testing.T) {
	fixture := newGuestInitialPhaseTestFixture(t)

	var missing context.Context

	counters, err := runGuestInitialPhaseWith(
		missing,
		profile.ModeStandard,
		fixture.local,
		fixture.external,
		fixture.operations(t, t.Context()),
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		len(fixture.calls) != 0 {
		t.Fatalf(
			"missing context accepted: calls=%v err=%v",
			fixture.calls,
			err,
		)
	}
}
