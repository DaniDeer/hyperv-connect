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

func TestGuestDHCPPreflightWithoutLease(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()

	fixture.interfaceObservation.addresses = nil
	fixture.routeObservation = nil

	err := validateGuestDormantNetworkWith(
		t.Context(),
		fixture.settings,
		fixture.platform,
		fixture.operations(),
	)

	if err != nil {
		t.Fatalf("persistent interface rejected before DHCP: %v", err)
	}

	if !slices.Equal(fixture.calls, []string{"interface"}) {
		t.Fatalf("premature runtime network observation: %v", fixture.calls)
	}
}

func TestGuestDHCPPreflightPreparedWithoutLease(t *testing.T) {
	for _, mode := range []profile.Mode{
		profile.ModeStandard,
		profile.ModeCapacity,
	} {
		fixture := newGuestNativePreflightTestFixture(t)
		observed := newGuestNetworkPreflightTestFixture()

		fixture.base.settings.Network = observed.settings
		observed.interfaceObservation.addresses = nil
		observed.routeObservation = nil

		operations := fixture.operations()

		operations.validateNetwork = func(
			ctx context.Context,
			settings profile.GuestNetworkProfile,
		) error {
			return validateGuestDormantNetworkWith(
				ctx,
				settings,
				"linux",
				observed.operations(),
			)
		}

		result, err := prepareNativeGuestPreflightWith(
			t.Context(),
			mode,
			fixture.base.settings,
			fixture.streams,
			operations,
		)

		if err != nil {
			t.Errorf("preflight cannot prepare stopped DHCP guest: %v", err)
			continue
		}

		if result.prepared.service != fixture.base.service ||
			result.prepared.service.owned ||
			result.prepared.service.closed ||
			result.prepared.reportDirectory != fixture.base.settings.ReportDirectory {
			t.Fatal("incorrect initial service or report ownership")
		}

		if !slices.Equal(observed.calls, []string{"interface"}) {
			t.Fatalf("premature runtime observation: %v", observed.calls)
		}

		if err := result.prepared.service.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGuestDHCPReadinessWaitsForLeaseAndRoute(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()

	fixture.interfaceObservation.addresses = nil
	fixture.routeObservation = nil

	waits := 0
	probes := 0

	service := &guestServiceLifecycle{
		owned: true,
		execute: func(
			_ context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			if operation != guestServiceShow {
				t.Fatal("unexpected service mutation during readiness")
			}

			return guestServiceLifecycleActiveState(), nil
		},
	}

	probe := bindGuestDHCPGatewayProbe(
		fixture.settings,
		func(
			ctx context.Context,
			settings profile.GuestNetworkProfile,
		) error {
			if settings != fixture.settings {
				t.Fatal("network identity changed")
			}

			if _, ok := ctx.Deadline(); !ok {
				t.Fatal("unbounded network observation")
			}

			return fixture.run(ctx)
		},
		func(
			_ context.Context,
			settings networkprobe.GatewayHTTPSettings,
		) error {
			probes++

			if waits != 2 {
				t.Error("HTTP attempted before DHCP address and route")
			}

			if settings.Source != fixture.settings.Address.Addr() ||
				settings.Gateway != fixture.settings.Gateway.Address {
				t.Fatal("gateway probe binding changed")
			}

			return nil
		},
	)

	err := waitForNativeGuestGatewayWith(
		t.Context(),
		service,
		fixture.settings,
		probe,
		func(
			_ context.Context,
			delay time.Duration,
		) error {
			if delay != guestGatewayReadinessInterval {
				t.Fatal("readiness retry timing changed")
			}

			waits++

			switch waits {
			case 1:
				fixture.interfaceObservation.addresses =
					[]netip.Prefix{fixture.settings.Address}

			case 2:
				fixture.routeObservation =
					[]guestRouteObservation{guestRouteTestObservation()}

			default:
				return errors.New("unexpected additional retry")
			}

			return nil
		},
	)

	if err != nil || waits != 2 || probes != 1 {
		t.Fatalf(
			"DHCP readiness not established correctly: waits=%d probes=%d err=%v",
			waits, probes, err,
		)
	}

	if !service.owned || service.closed {
		t.Fatal("readiness changed service ownership")
	}
}

func TestGuestDHCPReadinessRejectsWrongNetwork(t *testing.T) {
	for _, scenario := range []struct {
		name     string
		modify   func(*guestNetworkPreflightTestFixture)
		expected error
	}{
		{
			name: "wrong-prefix",
			modify: func(f *guestNetworkPreflightTestFixture) {
				f.interfaceObservation.addresses = []netip.Prefix{
					netip.MustParsePrefix("192.168.127.2/25"),
				}
			},
			expected: errGuestAddressUnavailable,
		},
		{
			name: "wrong-gateway",
			modify: func(f *guestNetworkPreflightTestFixture) {
				f.routeObservation[0].gateway =
					netip.MustParseAddr("192.168.127.254")
			},
			expected: errGuestDefaultRouteUnavailable,
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newGuestNetworkPreflightTestFixture()
			scenario.modify(fixture)

			probes := 0

			probe := bindGuestDHCPGatewayProbe(
				fixture.settings,
				func(
					ctx context.Context,
					_ profile.GuestNetworkProfile,
				) error {
					return fixture.run(ctx)
				},
				func(
					context.Context,
					networkprobe.GatewayHTTPSettings,
				) error {
					probes++
					return nil
				},
			)

			ctx, cancel := context.WithTimeout(
				t.Context(), time.Second,
			)
			defer cancel()

			err := probe(ctx, networkprobe.GatewayHTTPSettings{
				Source:  fixture.settings.Address.Addr(),
				Gateway: fixture.settings.Gateway.Address,
			})

			if !errors.Is(err, scenario.expected) || probes != 0 {
				t.Fatalf(
					"invalid DHCP network accepted: probes=%d err=%v",
					probes, err,
				)
			}
		})
	}
}
