package guest

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func TestGuestDHCPBoundaryDormantObservation(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()
	operations := fixture.operations()

	operations.observeRoutes = nil

	if err := validateGuestDormantNetworkWith(
		t.Context(),
		fixture.settings,
		"linux",
		operations,
	); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(fixture.calls, []string{"interface"}) {
		t.Fatalf("unexpected dormant observations: %v", fixture.calls)
	}
}

func TestGuestDHCPBoundaryInvalidInterface(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		modify func(*guestNetworkPreflightTestFixture)
	}{
		{
			name: "missing",
			modify: func(f *guestNetworkPreflightTestFixture) {
				f.interfaceObservation = guestInterfaceObservation{}
			},
		},
		{
			name: "foreign",
			modify: func(f *guestNetworkPreflightTestFixture) {
				f.interfaceObservation.name = "foreign0"
			},
		},
		{
			name: "invalid-index",
			modify: func(f *guestNetworkPreflightTestFixture) {
				f.interfaceObservation.index = -1
			},
		},
		{
			name: "malformed-address",
			modify: func(f *guestNetworkPreflightTestFixture) {
				f.interfaceObservation.addresses = []netip.Prefix{{}}
			},
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newGuestNetworkPreflightTestFixture()
			scenario.modify(fixture)

			err := validateGuestDormantNetworkWith(
				t.Context(),
				fixture.settings,
				"linux",
				fixture.operations(),
			)

			if !errors.Is(err, errGuestInterfaceUnavailable) ||
				!errors.Is(err, errGuestNetworkPreflightUnavailable) {
				t.Fatalf("invalid interface accepted: %v", err)
			}

			if !slices.Equal(fixture.calls, []string{"interface"}) {
				t.Fatalf("unexpected observations: %v", fixture.calls)
			}
		})
	}
}

func TestGuestDHCPBoundaryDormantPrerequisites(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()
	operations := fixture.operations()

	var missing context.Context

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()

	expired, release := context.WithDeadline(
		t.Context(), time.Now().Add(-time.Second),
	)
	defer release()

	invalid := fixture.settings
	invalid.Gateway.Address = netip.MustParseAddr("198.51.100.1")

	for _, scenario := range []struct {
		ctx        context.Context
		settings   profile.GuestNetworkProfile
		platform   string
		operations guestNetworkPreflightOperations
		expected   error
	}{
		{
			missing, fixture.settings, "linux", operations,
			errGuestNetworkPreflightUnavailable,
		},
		{
			t.Context(), fixture.settings, "linux",
			guestNetworkPreflightOperations{},
			errGuestNetworkPreflightUnavailable,
		},
		{
			t.Context(), fixture.settings, "windows", operations,
			errUnsupportedGuestPlatform,
		},
		{
			t.Context(), invalid, "linux", operations,
			errInvalidGuestInterfaceSettings,
		},
		{
			cancelled, fixture.settings, "linux", operations,
			context.Canceled,
		},
		{
			expired, fixture.settings, "linux", operations,
			context.DeadlineExceeded,
		},
	} {
		err := validateGuestDormantNetworkWith(
			scenario.ctx,
			scenario.settings,
			scenario.platform,
			scenario.operations,
		)

		if !errors.Is(err, scenario.expected) {
			t.Fatalf("invalid prerequisite accepted: %v", err)
		}
	}

	if len(fixture.calls) != 0 {
		t.Fatalf("invalid prerequisites performed observations: %v", fixture.calls)
	}
}

func TestGuestDHCPBoundaryDormantCombinedFailure(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	failure := errors.New("interface observation failed")
	fixture.interfaceError = failure
	fixture.afterInterface = cancel

	err := validateGuestDormantNetworkWith(
		ctx,
		fixture.settings,
		"linux",
		fixture.operations(),
	)

	for _, expected := range []error{
		errGuestNetworkPreflightUnavailable,
		errGuestInterfaceUnavailable,
		failure,
		context.Canceled,
	} {
		if !errors.Is(err, expected) {
			t.Fatalf("missing failure %v: %v", expected, err)
		}
	}

	if !slices.Equal(fixture.calls, []string{"interface"}) {
		t.Fatalf("unexpected observations: %v", fixture.calls)
	}
}

func TestGuestDHCPBoundaryNativeDormantCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := validateGuestDormantNetwork(
		ctx,
		guestInterfaceTestSettings(),
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("native cancellation lost: %v", err)
	}
}

func TestGuestDHCPBoundaryProbeDependencies(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()

	validate := func(
		context.Context,
		profile.GuestNetworkProfile,
	) error {
		t.Fatal("unexpected network validation")
		return nil
	}

	probe := guestGatewayNativeReadinessRejectHTTP(t)

	invalid := fixture.settings
	invalid.Address = netip.Prefix{}

	if bindGuestDHCPGatewayProbe(fixture.settings, nil, probe) != nil ||
		bindGuestDHCPGatewayProbe(fixture.settings, validate, nil) != nil ||
		bindGuestDHCPGatewayProbe(invalid, validate, probe) != nil {
		t.Fatal("invalid binding accepted")
	}

	bound := bindGuestDHCPGatewayProbe(
		fixture.settings, validate, probe,
	)

	if bound == nil {
		t.Fatal("valid binding rejected")
	}

	var missing context.Context

	expected := networkprobe.GatewayHTTPSettings{
		Source:  fixture.settings.Address.Addr(),
		Gateway: fixture.settings.Gateway.Address,
	}

	if err := bound(missing, expected); !errors.Is(err, errGuestGatewayReadiness) {
		t.Fatalf("missing context accepted: %v", err)
	}

	foreign := expected
	foreign.Source = netip.MustParseAddr("192.168.127.3")

	if err := bound(t.Context(), foreign); !errors.Is(err, errGuestGatewayReadiness) {
		t.Fatalf("foreign source accepted: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := bound(ctx, expected); !errors.Is(err, context.Canceled) {
		t.Fatalf("initial cancellation lost: %v", err)
	}
}

func TestGuestDHCPBoundaryProbeCancellation(t *testing.T) {
	network := guestInterfaceTestSettings()

	for _, stage := range []string{"validation", "http"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			failure := errors.New("injected observation failure")

			probes := 0

			bound := bindGuestDHCPGatewayProbe(
				network,
				func(
					context.Context,
					profile.GuestNetworkProfile,
				) error {
					if stage == "validation" {
						cancel()
						return failure
					}

					return nil
				},
				func(
					context.Context,
					networkprobe.GatewayHTTPSettings,
				) error {
					probes++
					cancel()
					return failure
				},
			)

			err := bound(ctx, networkprobe.GatewayHTTPSettings{
				Source:  network.Address.Addr(),
				Gateway: network.Gateway.Address,
			})

			if !errors.Is(err, errGuestGatewayReadiness) ||
				!errors.Is(err, failure) ||
				!errors.Is(err, context.Canceled) {
				t.Fatalf("combined failure lost: %v", err)
			}

			if (stage == "validation" && probes != 0) ||
				(stage == "http" && probes != 1) {
				t.Fatalf("incorrect HTTP invocation count: %d", probes)
			}
		})
	}
}

func TestGuestDHCPBoundaryReadinessTimeout(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()
	fixture.routeObservation = nil

	service := &guestServiceLifecycle{
		owned: true,
		execute: func(
			context.Context,
			guestServiceOperation,
		) (guestServiceState, error) {
			return guestServiceLifecycleActiveState(), nil
		},
	}

	ctx, cancel := context.WithTimeout(
		t.Context(), 200*time.Millisecond,
	)
	defer cancel()

	bound := bindGuestDHCPGatewayProbe(
		fixture.settings,
		func(
			execution context.Context,
			_ profile.GuestNetworkProfile,
		) error {
			return fixture.run(execution)
		},
		guestGatewayNativeReadinessRejectHTTP(t),
	)

	err := waitForNativeGuestGatewayWith(
		ctx,
		service,
		fixture.settings,
		bound,
		waitGuestGatewayRetry,
	)

	if !errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, errGuestDefaultRouteUnavailable) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("DHCP deadline failure lost: %v", err)
	}

	if !service.owned || service.closed {
		t.Fatal("readiness timeout changed service ownership")
	}
}
