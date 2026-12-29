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

type guestRecoveredPhaseTestFixture struct {
	local    networkprobe.LocalConnectivitySettings
	external networkprobe.ExternalProbeSettings

	counters   receipt.Counters
	operations []string

	failure error
	failAt  string

	cancel   context.CancelFunc
	cancelAt string

	waitForRelease bool
}

func newGuestRecoveredPhaseTestFixture() *guestRecoveredPhaseTestFixture {
	source := netip.MustParseAddr("192.0.2.2")

	return &guestRecoveredPhaseTestFixture{
		local: networkprobe.LocalConnectivitySettings{
			Source:      source,
			Gateway:     netip.MustParseAddr("192.0.2.1"),
			GatewayName: "gateway.hyperv-connect.test",
			DNSName:     "host.hyperv-connect.test",
			DNSAddress:  netip.MustParseAddr("192.0.2.10"),
		},
		external: networkprobe.ExternalProbeSettings{
			Source: source,
			TCPAllowed: [2]netip.AddrPort{
				netip.MustParseAddrPort("192.0.2.10:9001"),
				netip.MustParseAddrPort("192.0.2.10:9002"),
			},
			TCPDenied:  netip.MustParseAddrPort("192.0.2.10:9003"),
			UDPEcho:    netip.MustParseAddrPort("192.0.2.10:9000"),
			UDPAllowed: netip.MustParseAddrPort("192.0.2.10:53"),
			UDPDenied:  netip.MustParseAddrPort("192.0.2.10:9004"),
			DNSRCode:   3,
		},
		counters: receipt.Counters{
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         33,
			ReceivedBytes:     41,
		},
		failure: errors.New("recovered connectivity fixture failure"),
	}
}

func (fixture *guestRecoveredPhaseTestFixture) step(
	stage string,
) error {
	fixture.operations = append(fixture.operations, stage)

	if stage == fixture.cancelAt && fixture.cancel != nil {
		fixture.cancel()
	}

	if stage == fixture.failAt {
		return fixture.failure
	}

	return nil
}

func (fixture *guestRecoveredPhaseTestFixture) bindings(
	t *testing.T,
) guestRecoveredPhaseOperations {
	t.Helper()

	return guestRecoveredPhaseOperations{
		localConnectivity: func(
			_ context.Context,
			settings networkprobe.LocalConnectivitySettings,
		) error {
			if settings != fixture.local {
				t.Fatal("local connectivity settings changed")
			}

			return fixture.step("local")
		},
		recoveredProbes: func(
			_ context.Context,
			settings networkprobe.ExternalProbeSettings,
			waitForRelease bool,
		) (receipt.Counters, error) {
			if settings != fixture.external {
				t.Fatal("external recovered probe settings changed")
			}

			fixture.waitForRelease = waitForRelease

			return fixture.counters, fixture.step("recovered")
		},
	}
}

func (fixture *guestRecoveredPhaseTestFixture) run(
	t *testing.T,
	ctx context.Context,
	mode profile.Mode,
) (receipt.Counters, error) {
	t.Helper()

	return runGuestRecoveredPhaseWith(
		ctx,
		mode,
		fixture.local,
		fixture.external,
		fixture.bindings(t),
	)
}

func qualifyGuestRecoveredPhaseSequence(
	t *testing.T,
	mode profile.Mode,
	waitForRelease bool,
) {
	t.Helper()

	fixture := newGuestRecoveredPhaseTestFixture()

	result, err := fixture.run(t, t.Context(), mode)

	if err != nil ||
		result != fixture.counters ||
		fixture.waitForRelease != waitForRelease ||
		!reflect.DeepEqual(
			fixture.operations,
			[]string{"local", "recovered"},
		) {
		t.Fatalf(
			"recovered phase: result=%+v operations=%v retry=%t err=%v",
			result,
			fixture.operations,
			fixture.waitForRelease,
			err,
		)
	}
}

func TestGuestRecoveredPhaseStandardSequence(t *testing.T) {
	qualifyGuestRecoveredPhaseSequence(
		t,
		profile.ModeStandard,
		false,
	)
}

func TestGuestRecoveredPhaseCapacitySequence(t *testing.T) {
	qualifyGuestRecoveredPhaseSequence(
		t,
		profile.ModeCapacity,
		true,
	)
}

func TestGuestRecoveredPhaseStageFailures(t *testing.T) {
	tests := []struct {
		stage string
		want  []string
	}{
		{
			stage: "local",
			want:  []string{"local"},
		},
		{
			stage: "recovered",
			want:  []string{"local", "recovered"},
		},
	}

	for _, test := range tests {
		t.Run(test.stage, func(t *testing.T) {
			fixture := newGuestRecoveredPhaseTestFixture()
			fixture.failAt = test.stage

			result, err := fixture.run(
				t,
				t.Context(),
				profile.ModeStandard,
			)

			if result != (receipt.Counters{}) ||
				!errors.Is(err, errGuestRecoveredPhase) ||
				!errors.Is(err, fixture.failure) ||
				!reflect.DeepEqual(fixture.operations, test.want) {
				t.Fatalf(
					"stage failure: stage=%s operations=%v result=%+v err=%v",
					test.stage,
					fixture.operations,
					result,
					err,
				)
			}
		})
	}
}

func TestGuestRecoveredPhaseStageCancellation(t *testing.T) {
	tests := []struct {
		stage string
		want  []string
	}{
		{"local", []string{"local"}},
		{"recovered", []string{"local", "recovered"}},
	}

	for _, test := range tests {
		t.Run(test.stage, func(t *testing.T) {
			fixture := newGuestRecoveredPhaseTestFixture()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			fixture.cancel = cancel
			fixture.cancelAt = test.stage

			result, err := fixture.run(
				t,
				ctx,
				profile.ModeStandard,
			)

			if result != (receipt.Counters{}) ||
				!errors.Is(err, errGuestRecoveredPhase) ||
				!errors.Is(err, context.Canceled) ||
				!reflect.DeepEqual(fixture.operations, test.want) {
				t.Fatalf(
					"cancelled phase: stage=%s operations=%v err=%v",
					test.stage,
					fixture.operations,
					err,
				)
			}
		})
	}
}

func TestGuestRecoveredPhaseCombinedFailure(t *testing.T) {
	fixture := newGuestRecoveredPhaseTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	fixture.cancel = cancel
	fixture.cancelAt = "recovered"
	fixture.failAt = "recovered"

	result, err := fixture.run(
		t,
		ctx,
		profile.ModeCapacity,
	)

	if result != (receipt.Counters{}) ||
		!errors.Is(err, errGuestRecoveredPhase) ||
		!errors.Is(err, fixture.failure) ||
		!errors.Is(err, context.Canceled) ||
		!reflect.DeepEqual(
			fixture.operations,
			[]string{"local", "recovered"},
		) {
		t.Fatalf("combined recovered phase failure: %v", err)
	}
}

func TestGuestRecoveredPhaseInvalidCounters(t *testing.T) {
	tests := []struct {
		name   string
		change func(*receipt.Counters)
	}{
		{
			name: "empty counters",
			change: func(counters *receipt.Counters) {
				*counters = receipt.Counters{}
			},
		},
		{
			name: "multiple exchanges",
			change: func(counters *receipt.Counters) {
				counters.SentDatagrams = 2
				counters.ReceivedDatagrams = 2
			},
		},
		{
			name: "unbalanced datagrams",
			change: func(counters *receipt.Counters) {
				counters.ReceivedDatagrams = 0
			},
		},
		{
			name: "missing sent bytes",
			change: func(counters *receipt.Counters) {
				counters.SentBytes = 0
			},
		},
		{
			name: "negative received bytes",
			change: func(counters *receipt.Counters) {
				counters.ReceivedBytes = -1
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newGuestRecoveredPhaseTestFixture()

			test.change(&fixture.counters)

			result, err := fixture.run(
				t,
				t.Context(),
				profile.ModeStandard,
			)

			if result != (receipt.Counters{}) ||
				!errors.Is(err, errGuestRecoveredPhase) ||
				!reflect.DeepEqual(
					fixture.operations,
					[]string{"local", "recovered"},
				) {
				t.Fatalf("invalid recovered counters: %+v err=%v", result, err)
			}
		})
	}
}

func TestGuestRecoveredPhaseZeroDNSCode(t *testing.T) {
	fixture := newGuestRecoveredPhaseTestFixture()
	fixture.external.DNSRCode = 0

	result, err := fixture.run(
		t,
		t.Context(),
		profile.ModeStandard,
	)

	if err != nil ||
		result != fixture.counters ||
		!reflect.DeepEqual(
			fixture.operations,
			[]string{"local", "recovered"},
		) {
		t.Fatalf("zero DNS response code rejected: %v", err)
	}
}

func TestGuestRecoveredPhaseCancelledBeforeStart(t *testing.T) {
	fixture := newGuestRecoveredPhaseTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	result, err := fixture.run(
		t,
		ctx,
		profile.ModeStandard,
	)

	if result != (receipt.Counters{}) ||
		!errors.Is(err, errGuestRecoveredPhase) ||
		!errors.Is(err, context.Canceled) ||
		len(fixture.operations) != 0 {
		t.Fatalf("cancelled recovered phase: %v", err)
	}
}

func TestGuestRecoveredPhaseInvalidSettings(t *testing.T) {
	tests := []struct {
		name   string
		change func(*guestRecoveredPhaseTestFixture)
	}{
		{
			name: "invalid local settings",
			change: func(fixture *guestRecoveredPhaseTestFixture) {
				fixture.local = networkprobe.LocalConnectivitySettings{}
			},
		},
		{
			name: "invalid external settings",
			change: func(fixture *guestRecoveredPhaseTestFixture) {
				fixture.external = networkprobe.ExternalProbeSettings{}
			},
		},
		{
			name: "inconsistent source addresses",
			change: func(fixture *guestRecoveredPhaseTestFixture) {
				fixture.external.Source =
					netip.MustParseAddr("192.0.2.3")
			},
		},
		{
			name: "invalid DNS response code",
			change: func(fixture *guestRecoveredPhaseTestFixture) {
				fixture.external.DNSRCode = 16
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newGuestRecoveredPhaseTestFixture()

			test.change(fixture)

			result, err := fixture.run(
				t,
				t.Context(),
				profile.ModeStandard,
			)

			if result != (receipt.Counters{}) ||
				!errors.Is(err, errInvalidGuestRecoveredPhase) ||
				len(fixture.operations) != 0 {
				t.Fatalf("invalid recovered phase settings: %v", err)
			}
		})
	}

	fixture := newGuestRecoveredPhaseTestFixture()

	var invalid profile.Mode

	result, err := fixture.run(t, t.Context(), invalid)

	if result != (receipt.Counters{}) ||
		!errors.Is(err, errInvalidGuestRecoveredPhase) ||
		len(fixture.operations) != 0 {
		t.Fatalf("invalid recovered phase mode: %v", err)
	}
}

func TestGuestRecoveredPhaseInvalidDependencies(t *testing.T) {
	tests := []struct {
		name   string
		change func(*guestRecoveredPhaseOperations)
	}{
		{
			name: "missing local probe",
			change: func(operations *guestRecoveredPhaseOperations) {
				operations.localConnectivity = nil
			},
		},
		{
			name: "missing recovered probe",
			change: func(operations *guestRecoveredPhaseOperations) {
				operations.recoveredProbes = nil
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newGuestRecoveredPhaseTestFixture()

			operations := fixture.bindings(t)

			test.change(&operations)

			result, err := runGuestRecoveredPhaseWith(
				t.Context(),
				profile.ModeStandard,
				fixture.local,
				fixture.external,
				operations,
			)

			if result != (receipt.Counters{}) ||
				!errors.Is(err, errInvalidGuestRecoveredPhase) ||
				len(fixture.operations) != 0 {
				t.Fatalf("invalid recovered dependencies: %v", err)
			}
		})
	}
}

func TestGuestRecoveredPhaseMissingContext(t *testing.T) {
	fixture := newGuestRecoveredPhaseTestFixture()

	var missing context.Context

	result, err := fixture.run(
		t,
		missing,
		profile.ModeStandard,
	)

	if result != (receipt.Counters{}) ||
		!errors.Is(err, errInvalidGuestRecoveredPhase) ||
		len(fixture.operations) != 0 {
		t.Fatalf("missing recovered phase context: %v", err)
	}
}

func newGuestRecoveredPhasePreparedFixture(
	t *testing.T,
	mode profile.Mode,
	probes *guestRecoveredPhaseTestFixture,
) *guestNativeTransportRecoveryTestFixture {
	t.Helper()

	fixture := newGuestNativeTransportRecoveryTestFixture(t, mode)

	fixture.prepared.local = probes.local
	fixture.prepared.external = probes.external

	return fixture
}

func TestGuestRecoveredPhaseNativeBinding(t *testing.T) {
	for _, mode := range []profile.Mode{
		profile.ModeStandard,
		profile.ModeCapacity,
	} {
		probes := newGuestRecoveredPhaseTestFixture()

		fixture := newGuestRecoveredPhasePreparedFixture(
			t,
			mode,
			probes,
		)

		result, err := runNativeGuestRecoveredPhaseWith(
			t.Context(),
			fixture.prepared,
			probes.bindings(t),
		)

		if err != nil ||
			result != probes.counters ||
			probes.waitForRelease != (mode == profile.ModeCapacity) ||
			!reflect.DeepEqual(
				probes.operations,
				[]string{"local", "recovered"},
			) ||
			len(fixture.operations) != 0 ||
			!fixture.prepared.service.owned ||
			fixture.prepared.service.closed {
			t.Fatalf(
				"native recovered binding: mode=%v result=%+v err=%v",
				mode,
				result,
				err,
			)
		}
	}
}

func TestGuestRecoveredPhaseNativeInvalidOwnership(t *testing.T) {
	tests := []struct {
		name   string
		change func(*guestPreflight)
	}{
		{
			name: "missing service",
			change: func(prepared *guestPreflight) {
				prepared.service = nil
			},
		},
		{
			name: "unowned service",
			change: func(prepared *guestPreflight) {
				prepared.service.owned = false
			},
		},
		{
			name: "closed service",
			change: func(prepared *guestPreflight) {
				prepared.service.closed = true
			},
		},
		{
			name: "inconsistent gateway",
			change: func(prepared *guestPreflight) {
				prepared.network.Gateway.Address =
					netip.MustParseAddr("192.0.2.3")
			},
		},
		{
			name: "missing report directory",
			change: func(prepared *guestPreflight) {
				prepared.reportDirectory = ""
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			probes := newGuestRecoveredPhaseTestFixture()

			fixture := newGuestRecoveredPhasePreparedFixture(
				t,
				profile.ModeStandard,
				probes,
			)

			test.change(&fixture.prepared)

			result, err := runNativeGuestRecoveredPhaseWith(
				t.Context(),
				fixture.prepared,
				probes.bindings(t),
			)

			if result != (receipt.Counters{}) ||
				!errors.Is(err, errInvalidGuestRecoveredPhase) ||
				len(fixture.operations) != 0 ||
				len(probes.operations) != 0 {
				t.Fatalf("invalid prepared ownership: %v", err)
			}
		})
	}
}

func TestGuestRecoveredPhaseNativeCancelled(t *testing.T) {
	probes := newGuestRecoveredPhaseTestFixture()

	fixture := newGuestRecoveredPhasePreparedFixture(
		t,
		profile.ModeStandard,
		probes,
	)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	result, err := runNativeGuestRecoveredPhase(
		ctx,
		fixture.prepared,
	)

	if result != (receipt.Counters{}) ||
		!errors.Is(err, errGuestRecoveredPhase) ||
		!errors.Is(err, context.Canceled) ||
		len(fixture.operations) != 0 ||
		!fixture.prepared.service.owned ||
		fixture.prepared.service.closed {
		t.Fatalf("cancelled native recovered phase: %v", err)
	}
}
