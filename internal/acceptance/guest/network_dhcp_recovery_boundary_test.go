package guest

import (
	"context"
	"errors"
	"net/netip"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
)

func guestDHCPRecoveryBoundaryRejectHTTP(
	t *testing.T,
) guestNativeGatewayRecoveryObserve {
	t.Helper()

	return func(
		context.Context,
		networkprobe.GatewayHTTPSettings,
	) (networkprobe.GatewayHTTPObservation, error) {
		t.Fatal("unexpected native HTTP observation")
		return 0, nil
	}
}

func TestGuestDHCPRecoveryBoundaryDifferentPrefix(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()

	fixture.interfaceObservation.addresses = []netip.Prefix{
		netip.MustParsePrefix("192.168.127.2/25"),
	}

	settings, valid := guestNativeGatewayRecoverySettings(fixture.settings)
	if !valid {
		t.Fatal("invalid fixture")
	}

	probes := 0

	interrupted := bindGuestDHCPRecoveryObservation(
		fixture.settings,
		networkprobe.GatewayHTTPUnavailable,
		fixture.operations(),
		func(
			context.Context,
			networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			probes++
			return networkprobe.GatewayHTTPReachable, nil
		},
	)

	state, err := interrupted(t.Context(), settings)

	if err != nil ||
		state != networkprobe.GatewayHTTPReachable ||
		probes != 1 {
		t.Fatalf("prefix mismatch falsely establishes interruption: %v %v",
			state, err)
	}

	recovered := bindGuestDHCPRecoveryObservation(
		fixture.settings,
		networkprobe.GatewayHTTPReachable,
		fixture.operations(),
		guestDHCPRecoveryBoundaryRejectHTTP(t),
	)

	state, err = recovered(t.Context(), settings)

	if err != nil || state != networkprobe.GatewayHTTPUnavailable {
		t.Fatalf("incorrect prefix accepted as restoration: %v %v",
			state, err)
	}

	if !slices.Equal(fixture.calls, []string{"interface", "interface"}) {
		t.Fatalf("unexpected observations: %v", fixture.calls)
	}
}

func TestGuestDHCPRecoveryBoundaryInvalidInterface(t *testing.T) {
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

			settings, valid := guestNativeGatewayRecoverySettings(
				fixture.settings,
			)
			if !valid {
				t.Fatal("invalid fixture")
			}

			observe := bindGuestDHCPRecoveryObservation(
				fixture.settings,
				networkprobe.GatewayHTTPUnavailable,
				fixture.operations(),
				guestDHCPRecoveryBoundaryRejectHTTP(t),
			)

			state, err := observe(t.Context(), settings)

			if state != 0 || !errors.Is(err, errGuestInterfaceUnavailable) {
				t.Fatalf("invalid interface accepted: %v %v", state, err)
			}
		})
	}
}

func TestGuestDHCPRecoveryBoundaryRouteValidation(t *testing.T) {
	for _, scenario := range []struct {
		name          string
		modify        func(*guestNetworkPreflightTestFixture)
		expectedError error
	}{
		{
			name: "wrong-gateway",
			modify: func(f *guestNetworkPreflightTestFixture) {
				f.routeObservation[0].gateway =
					netip.MustParseAddr("192.168.127.254")
			},
		},
		{
			name: "inactive",
			modify: func(f *guestNetworkPreflightTestFixture) {
				f.routeObservation[0].active = false
			},
		},
		{
			name: "malformed",
			modify: func(f *guestNetworkPreflightTestFixture) {
				f.routeObservation = []guestRouteObservation{{}}
			},
			expectedError: errGuestRouteObservationUnavailable,
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newGuestNetworkPreflightTestFixture()
			scenario.modify(fixture)

			settings, valid := guestNativeGatewayRecoverySettings(
				fixture.settings,
			)
			if !valid {
				t.Fatal("invalid fixture")
			}

			observe := bindGuestDHCPRecoveryObservation(
				fixture.settings,
				networkprobe.GatewayHTTPReachable,
				fixture.operations(),
				guestDHCPRecoveryBoundaryRejectHTTP(t),
			)

			state, err := observe(t.Context(), settings)

			if scenario.expectedError == nil {
				if err != nil || state != networkprobe.GatewayHTTPUnavailable {
					t.Fatalf("incorrect route accepted: %v %v", state, err)
				}
			} else if state != 0 || !errors.Is(err, scenario.expectedError) {
				t.Fatalf("route observation failure concealed: %v %v",
					state, err)
			}
		})
	}
}

func TestGuestDHCPRecoveryBoundaryDependencies(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()
	operations := fixture.operations()

	probe := guestDHCPRecoveryBoundaryRejectHTTP(t)

	invalid := fixture.settings
	invalid.Address = netip.Prefix{}

	if bindGuestDHCPRecoveryObservation(
		invalid, networkprobe.GatewayHTTPReachable, operations, probe,
	) != nil ||
		bindGuestDHCPRecoveryObservation(
			fixture.settings, 0, operations, probe,
		) != nil ||
		bindGuestDHCPRecoveryObservation(
			fixture.settings, networkprobe.GatewayHTTPReachable,
			guestNetworkPreflightOperations{}, probe,
		) != nil ||
		bindGuestDHCPRecoveryObservation(
			fixture.settings, networkprobe.GatewayHTTPReachable,
			operations, nil,
		) != nil {
		t.Fatal("invalid recovery binding accepted")
	}

	operations.observeRoutes = nil

	if bindGuestDHCPRecoveryObservation(
		fixture.settings, networkprobe.GatewayHTTPReachable,
		operations, probe,
	) != nil {
		t.Fatal("restoration without route observation accepted")
	}

	observe := bindGuestDHCPRecoveryObservation(
		fixture.settings,
		networkprobe.GatewayHTTPUnavailable,
		operations,
		probe,
	)

	if observe == nil {
		t.Fatal("interruption unnecessarily requires route observation")
	}

	settings, valid := guestNativeGatewayRecoverySettings(fixture.settings)
	if !valid {
		t.Fatal("invalid fixture")
	}

	var missing context.Context

	if _, err := observe(missing, settings); !errors.Is(
		err, errInvalidGuestGatewayRecoveryObservation,
	) {
		t.Fatalf("missing context accepted: %v", err)
	}

	foreign := settings
	foreign.Source = netip.MustParseAddr("192.168.127.3")

	if _, err := observe(t.Context(), foreign); !errors.Is(
		err, errInvalidGuestGatewayRecoveryObservation,
	) {
		t.Fatalf("foreign source accepted: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := observe(ctx, settings); !errors.Is(err, context.Canceled) {
		t.Fatalf("initial cancellation lost: %v", err)
	}

	if len(fixture.calls) != 0 {
		t.Fatalf("invalid prerequisites performed observations: %v",
			fixture.calls)
	}
}

func TestGuestDHCPRecoveryBoundaryObservationCancellation(t *testing.T) {
	for _, stage := range []string{"interface", "route"} {
		t.Run(stage, func(t *testing.T) {
			fixture := newGuestNetworkPreflightTestFixture()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			failure := errors.New("injected observation failure")

			if stage == "interface" {
				fixture.interfaceError = failure
				fixture.afterInterface = cancel
			} else {
				fixture.routeError = failure
				fixture.afterRoutes = cancel
			}

			settings, valid := guestNativeGatewayRecoverySettings(
				fixture.settings,
			)
			if !valid {
				t.Fatal("invalid fixture")
			}

			observe := bindGuestDHCPRecoveryObservation(
				fixture.settings,
				networkprobe.GatewayHTTPReachable,
				fixture.operations(),
				guestDHCPRecoveryBoundaryRejectHTTP(t),
			)

			state, err := observe(ctx, settings)

			if state != 0 ||
				!errors.Is(err, failure) ||
				!errors.Is(err, context.Canceled) {
				t.Fatalf("combined failure concealed: %v %v", state, err)
			}
		})
	}
}

func TestGuestDHCPRecoveryBoundaryCombinedSocketFailure(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()

	settings, valid := guestNativeGatewayRecoverySettings(fixture.settings)
	if !valid {
		t.Fatal("invalid fixture")
	}

	failure := errors.New("socket management failed")

	observe := bindGuestDHCPRecoveryObservation(
		fixture.settings,
		networkprobe.GatewayHTTPUnavailable,
		fixture.operations(),
		func(
			context.Context,
			networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			return 0, errors.Join(syscall.EADDRNOTAVAIL, failure)
		},
	)

	state, err := observe(t.Context(), settings)

	if state != 0 ||
		!errors.Is(err, failure) ||
		!errors.Is(err, syscall.EADDRNOTAVAIL) {
		t.Fatalf("combined socket failure concealed: %v %v", state, err)
	}
}

func TestGuestDHCPRecoveryBoundaryRestorationTimeout(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()
	fixture.interfaceObservation.addresses = nil

	ctx, cancel := context.WithTimeout(
		t.Context(), 200*time.Millisecond,
	)
	defer cancel()

	observe := bindGuestDHCPRecoveryObservation(
		fixture.settings,
		networkprobe.GatewayHTTPReachable,
		fixture.operations(),
		guestDHCPRecoveryBoundaryRejectHTTP(t),
	)

	err := waitForNativeGuestGatewayRecoveryWith(
		ctx,
		fixture.settings,
		networkprobe.GatewayHTTPReachable,
		observe,
		waitGuestGatewayRetry,
	)

	if !errors.Is(err, errGuestNativeGatewayRecovery) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("missing DHCP lease did not respect deadline: %v", err)
	}
}

func TestGuestDHCPRecoveryBoundaryNativeSourceAbsence(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native Linux interface observation")
	}

	network := guestInterfaceTestSettings()
	network.Interface = "lo"
	network.Address = netip.MustParsePrefix("192.0.2.2/24")
	network.Gateway.Address = netip.MustParseAddr("192.0.2.1")

	observed, err := observeGuestInterface(t.Context(), network.Interface)
	if err != nil {
		t.Fatal(err)
	}

	for _, address := range observed.addresses {
		if address.Addr() == network.Address.Addr() {
			t.Skip("documentation address already present on loopback")
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	if err := waitForNativeGuestGatewayInterruption(ctx, network); err != nil {
		t.Fatalf("native source absence not recognized: %v", err)
	}

	t.Log("Independent native source-address absence verified")
}
