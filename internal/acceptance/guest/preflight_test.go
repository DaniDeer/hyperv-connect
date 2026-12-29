package guest

import (
	"context"
	"errors"
	"net/netip"
	"path/filepath"
	"slices"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func guestPreflightTestStages() []string {
	return []string{
		"operator",
		"report",
		"network",
		"service",
		"create",
	}
}

type guestPreflightTestFixture struct {
	t        *testing.T
	settings profile.GuestProfile
	service  *guestServiceLifecycle

	calls    []string
	failAt   string
	cancelAt string
	cancel   context.CancelFunc
	failure  error
}

func newGuestPreflightTestFixture(
	t *testing.T,
) *guestPreflightTestFixture {
	t.Helper()

	return &guestPreflightTestFixture{
		t: t,
		settings: profile.GuestProfile{
			ReportDirectory: filepath.Join(t.TempDir(), "evidence"),
			Network: profile.GuestNetworkProfile{
				Interface: "tap0",
				Address:   netip.MustParsePrefix("192.0.2.2/24"),
				Gateway: profile.GuestGatewayProfile{
					Address: netip.MustParseAddr("192.0.2.1"),
					Name:    "gateway.hyperv-connect.test",
				},
			},
			Probes: profile.GuestProbesProfile{
				DNS: profile.GuestDNSProfile{
					FQDN:          "example.test",
					ExpectedIPv4:  netip.MustParseAddr("192.0.2.42"),
					ExpectedRCode: 3,
				},
				TCP: profile.GuestTCPProfile{
					Allowed: [2]netip.AddrPort{
						netip.MustParseAddrPort("192.0.2.10:9001"),
						netip.MustParseAddrPort("192.0.2.10:9002"),
					},
					Denied: netip.MustParseAddrPort("192.0.2.10:9003"),
				},
				UDP: profile.GuestUDPProfile{
					Echo:    netip.MustParseAddrPort("192.0.2.1:9000"),
					Allowed: netip.MustParseAddrPort("192.0.2.10:53"),
					Denied:  netip.MustParseAddrPort("192.0.2.10:5353"),
				},
			},
		},
		service: &guestServiceLifecycle{
			execute: func(
				context.Context,
				guestServiceOperation,
			) (guestServiceState, error) {
				t.Fatal("preflight executed an independent service operation")
				return guestServiceState{}, nil
			},
		},
		failure: errors.New("guest preflight fixture failure"),
	}
}

func (f *guestPreflightTestFixture) step(name string) error {
	f.calls = append(f.calls, name)

	if f.cancelAt == name && f.cancel != nil {
		f.cancel()
	}

	if f.failAt == name {
		return f.failure
	}

	return nil
}

func (f *guestPreflightTestFixture) operations() guestPreflightOperations {
	return guestPreflightOperations{
		validateOperator: func(context.Context) error {
			return f.step("operator")
		},
		validateReport: func(
			_ context.Context,
			destination string,
		) error {
			if destination != f.settings.ReportDirectory {
				f.t.Fatalf("unexpected report destination: %q", destination)
			}

			return f.step("report")
		},
		validateNetwork: func(
			_ context.Context,
			network profile.GuestNetworkProfile,
		) error {
			if network != f.settings.Network {
				f.t.Fatalf("unexpected network configuration: %+v", network)
			}

			return f.step("network")
		},
		prepareService: func(
			context.Context,
		) (*guestServiceLifecycle, error) {
			if err := f.step("service"); err != nil {
				return nil, err
			}

			return f.service, nil
		},
		createReport: func(
			_ context.Context,
			destination string,
		) (bool, error) {
			if destination != f.settings.ReportDirectory {
				f.t.Fatalf("unexpected directory creation: %q", destination)
			}

			if err := f.step("create"); err != nil {
				return false, err
			}

			return true, nil
		},
	}
}

func TestGuestPreflightValid(t *testing.T) {
	for _, test := range []struct {
		name string
		mode profile.Mode
	}{
		{"standard", profile.ModeStandard},
		{"capacity", profile.ModeCapacity},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newGuestPreflightTestFixture(t)

			result, err := prepareGuestPreflightWith(
				t.Context(),
				test.mode,
				f.settings,
				f.operations(),
			)

			if err != nil {
				t.Fatalf("valid guest preflight rejected: %v", err)
			}

			if !slices.Equal(f.calls, guestPreflightTestStages()) {
				t.Fatalf("unexpected preflight sequence: %v", f.calls)
			}

			if result.mode != test.mode ||
				result.network != f.settings.Network ||
				result.reportDirectory != f.settings.ReportDirectory ||
				result.service != f.service {
				t.Fatalf("unexpected prepared result: %+v", result)
			}

			if !result.service.valid() ||
				result.service.owned ||
				result.service.closed {
				t.Fatal("preflight transferred invalid service ownership")
			}

			expectedExternal := networkprobe.ExternalProbeSettings{
				Source:     netip.MustParseAddr("192.0.2.2"),
				TCPAllowed: f.settings.Probes.TCP.Allowed,
				TCPDenied:  f.settings.Probes.TCP.Denied,
				UDPEcho:    f.settings.Probes.UDP.Echo,
				UDPAllowed: f.settings.Probes.UDP.Allowed,
				UDPDenied:  f.settings.Probes.UDP.Denied,
				DNSRCode:   3,
			}

			expectedLocal := networkprobe.LocalConnectivitySettings{
				Source:      netip.MustParseAddr("192.0.2.2"),
				Gateway:     netip.MustParseAddr("192.0.2.1"),
				GatewayName: "gateway.hyperv-connect.test",
				DNSName:     "example.test",
				DNSAddress:  netip.MustParseAddr("192.0.2.42"),
			}

			if result.external != expectedExternal ||
				result.local != expectedLocal {
				t.Fatalf("incorrect probe configuration mapping: %+v", result)
			}

			if err := result.service.Close(t.Context()); err != nil {
				t.Fatalf("prepared service cleanup: %v", err)
			}
		})
	}
}

func TestGuestPreflightStageFailures(t *testing.T) {
	stages := guestPreflightTestStages()

	for index, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			f := newGuestPreflightTestFixture(t)
			f.failAt = stage

			result, err := prepareGuestPreflightWith(
				t.Context(),
				profile.ModeStandard,
				f.settings,
				f.operations(),
			)

			if result != (guestPreflight{}) ||
				!errors.Is(err, errGuestPreflight) ||
				!errors.Is(err, f.failure) {
				t.Fatalf("stage failure result: %+v %v", result, err)
			}

			if !slices.Equal(f.calls, stages[:index+1]) {
				t.Fatalf("operation continued after failure: %v", f.calls)
			}

			if f.service.closed != (stage == "create") ||
				f.service.owned {
				t.Fatal("incorrect service cleanup after failure")
			}
		})
	}
}

func TestGuestPreflightStageCancellation(t *testing.T) {
	stages := guestPreflightTestStages()

	for index, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			f := newGuestPreflightTestFixture(t)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			f.cancelAt = stage
			f.cancel = cancel

			result, err := prepareGuestPreflightWith(
				ctx,
				profile.ModeCapacity,
				f.settings,
				f.operations(),
			)

			expected := guestPreflight{}
			if stage == "create" {
				expected.reportDirectory = f.settings.ReportDirectory
			}

			if result != expected ||
				!errors.Is(err, errGuestPreflight) ||
				!errors.Is(err, context.Canceled) {
				t.Fatalf("stage cancellation result: %+v %v", result, err)
			}

			if !slices.Equal(f.calls, stages[:index+1]) {
				t.Fatalf("operation continued after cancellation: %v", f.calls)
			}

			if f.service.closed != (stage == "service" || stage == "create") ||
				f.service.owned {
				t.Fatal("incorrect service cleanup after cancellation")
			}
		})
	}
}

func TestGuestPreflightInvalidSettings(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*profile.GuestProfile)
	}{
		{
			"missing interface",
			func(settings *profile.GuestProfile) {
				settings.Network.Interface = ""
			},
		},
		{
			"invalid prefix",
			func(settings *profile.GuestProfile) {
				settings.Network.Address = netip.Prefix{}
			},
		},
		{
			"gateway outside prefix",
			func(settings *profile.GuestProfile) {
				settings.Network.Gateway.Address =
					netip.MustParseAddr("198.51.100.1")
			},
		},
		{
			"invalid external endpoint",
			func(settings *profile.GuestProfile) {
				settings.Probes.TCP.Allowed[0] = netip.AddrPort{}
			},
		},
		{
			"invalid local DNS name",
			func(settings *profile.GuestProfile) {
				settings.Probes.DNS.FQDN = ""
			},
		},
		{
			"invalid report path",
			func(settings *profile.GuestProfile) {
				settings.ReportDirectory = "relative"
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newGuestPreflightTestFixture(t)
			test.mutate(&f.settings)

			result, err := prepareGuestPreflightWith(
				t.Context(),
				profile.ModeStandard,
				f.settings,
				f.operations(),
			)

			if result != (guestPreflight{}) ||
				!errors.Is(err, errGuestPreflight) ||
				len(f.calls) != 0 {
				t.Fatalf("invalid settings accepted: %+v %v %v",
					result, err, f.calls)
			}
		})
	}

	f := newGuestPreflightTestFixture(t)

	var invalidMode profile.Mode

	result, err := prepareGuestPreflightWith(
		t.Context(),
		invalidMode,
		f.settings,
		f.operations(),
	)

	if result != (guestPreflight{}) ||
		!errors.Is(err, errGuestPreflight) ||
		len(f.calls) != 0 {
		t.Fatalf("invalid mode accepted: %+v %v %v", result, err, f.calls)
	}
}

func TestGuestPreflightInvalidDependencies(t *testing.T) {
	f := newGuestPreflightTestFixture(t)

	var missing context.Context

	for _, test := range []struct {
		ctx context.Context
		ops guestPreflightOperations
	}{
		{missing, f.operations()},
		{t.Context(), guestPreflightOperations{}},
	} {
		result, err := prepareGuestPreflightWith(
			test.ctx,
			profile.ModeStandard,
			f.settings,
			test.ops,
		)

		if result != (guestPreflight{}) ||
			!errors.Is(err, errGuestPreflight) ||
			len(f.calls) != 0 {
			t.Fatalf("invalid dependencies accepted: %+v %v", result, err)
		}
	}
}

func TestGuestPreflightCancelledBeforeStart(t *testing.T) {
	f := newGuestPreflightTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	result, err := prepareGuestPreflightWith(
		ctx,
		profile.ModeStandard,
		f.settings,
		f.operations(),
	)

	if result != (guestPreflight{}) ||
		!errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, context.Canceled) ||
		len(f.calls) != 0 {
		t.Fatalf("initial cancellation result: %+v %v %v",
			result, err, f.calls)
	}
}

func TestGuestPreflightInconsistentService(t *testing.T) {
	for _, kind := range []string{
		"missing",
		"invalid",
		"closed",
		"owned",
	} {
		t.Run(kind, func(t *testing.T) {
			f := newGuestPreflightTestFixture(t)

			switch kind {
			case "missing":
				f.service = nil

			case "invalid":
				f.service = &guestServiceLifecycle{}

			case "closed":
				f.service.closed = true

			case "owned":
				f.service.owned = true
			}

			result, err := prepareGuestPreflightWith(
				t.Context(),
				profile.ModeStandard,
				f.settings,
				f.operations(),
			)

			if result != (guestPreflight{}) ||
				!errors.Is(err, errGuestPreflight) ||
				!errors.Is(err, errGuestPreflightOwnership) {
				t.Fatalf("inconsistent prepared service: %+v %v", result, err)
			}

			if !slices.Equal(f.calls, guestPreflightTestStages()[:4]) {
				t.Fatalf("invalid service reached report creation: %v", f.calls)
			}

			if kind == "owned" &&
				(!f.service.owned || f.service.closed) {
				t.Fatal("foreign service ownership modified")
			}
		})
	}
}

func TestGuestPreflightInconsistentPreparationFailure(t *testing.T) {
	f := newGuestPreflightTestFixture(t)
	ops := f.operations()

	ops.prepareService = func(
		context.Context,
	) (*guestServiceLifecycle, error) {
		f.calls = append(f.calls, "service")
		return f.service, f.failure
	}

	result, err := prepareGuestPreflightWith(
		t.Context(),
		profile.ModeStandard,
		f.settings,
		ops,
	)

	if result != (guestPreflight{}) ||
		!errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, f.failure) ||
		!f.service.closed ||
		f.service.owned {
		t.Fatalf("inconsistent preparation failure: %+v %v", result, err)
	}

	if !slices.Equal(f.calls, guestPreflightTestStages()[:4]) {
		t.Fatalf("preparation failure reached report creation: %v", f.calls)
	}
}

func TestGuestPreflightMissingCreation(t *testing.T) {
	f := newGuestPreflightTestFixture(t)
	ops := f.operations()

	ops.createReport = func(
		context.Context,
		string,
	) (bool, error) {
		f.calls = append(f.calls, "create")
		return false, nil
	}

	result, err := prepareGuestPreflightWith(
		t.Context(),
		profile.ModeStandard,
		f.settings,
		ops,
	)

	if result != (guestPreflight{}) ||
		!errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, errGuestPreflightOwnership) ||
		!f.service.closed ||
		f.service.owned {
		t.Fatalf("missing directory acquisition: %+v %v", result, err)
	}
}

func TestGuestPreflightCreatedWithFailure(t *testing.T) {
	f := newGuestPreflightTestFixture(t)
	ops := f.operations()

	ops.createReport = func(
		context.Context,
		string,
	) (bool, error) {
		f.calls = append(f.calls, "create")
		return true, f.failure
	}

	result, err := prepareGuestPreflightWith(
		t.Context(),
		profile.ModeStandard,
		f.settings,
		ops,
	)

	expected := guestPreflight{
		reportDirectory: f.settings.ReportDirectory,
	}

	if result != expected ||
		!errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, f.failure) ||
		!f.service.closed ||
		f.service.owned {
		t.Fatalf("acquired report identity lost: %+v %v", result, err)
	}
}

func TestGuestPreflightCombinedFailure(t *testing.T) {
	f := newGuestPreflightTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.failAt = "network"
	f.cancelAt = "network"
	f.cancel = cancel

	result, err := prepareGuestPreflightWith(
		ctx,
		profile.ModeStandard,
		f.settings,
		f.operations(),
	)

	if result != (guestPreflight{}) ||
		!errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, f.failure) ||
		!errors.Is(err, context.Canceled) ||
		!slices.Equal(f.calls, guestPreflightTestStages()[:3]) {
		t.Fatalf("combined preflight failure: %+v %v %v",
			result, err, f.calls)
	}
}
