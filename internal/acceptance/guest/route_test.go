package guest

import (
	"errors"
	"net/netip"
	"testing"
)

func guestRouteTestObservation() guestRouteObservation {
	return guestRouteObservation{
		interfaceName: "hvconnect0",
		destination:   netip.MustParsePrefix("0.0.0.0/0"),
		gateway:       netip.MustParseAddr("192.168.127.1"),
		active:        true,
		viaGateway:    true,
	}
}

func TestGuestRouteValid(t *testing.T) {
	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		[]guestRouteObservation{
			guestRouteTestObservation(),
		},
	)

	if err != nil {
		t.Fatalf("valid guest default route rejected: %v", err)
	}
}

func TestGuestRouteAdditionalRoutes(t *testing.T) {
	observed := []guestRouteObservation{
		{
			interfaceName: "eth0",
			destination:   netip.MustParsePrefix("0.0.0.0/0"),
			gateway:       netip.MustParseAddr("10.0.0.1"),
			active:        true,
			viaGateway:    true,
		},
		{
			interfaceName: "hvconnect0",
			destination:   netip.MustParsePrefix("192.168.127.0/24"),
			gateway:       netip.IPv4Unspecified(),
			active:        true,
		},
		guestRouteTestObservation(),
	}

	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		observed,
	)

	if err != nil {
		t.Fatalf("additional legitimate routes rejected: %v", err)
	}
}

func TestGuestRouteMissing(t *testing.T) {
	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		nil,
	)

	if !errors.Is(err, errGuestDefaultRouteUnavailable) {
		t.Fatalf("missing default route not rejected: %v", err)
	}
}

func TestGuestRouteWrongInterface(t *testing.T) {
	observed := guestRouteTestObservation()
	observed.interfaceName = "eth0"

	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		[]guestRouteObservation{observed},
	)

	if !errors.Is(err, errGuestDefaultRouteUnavailable) {
		t.Fatalf("default route on unrelated interface accepted: %v", err)
	}
}

func TestGuestRouteWrongGateway(t *testing.T) {
	observed := guestRouteTestObservation()
	observed.gateway = netip.MustParseAddr("192.168.127.254")

	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		[]guestRouteObservation{observed},
	)

	if !errors.Is(err, errGuestDefaultRouteUnavailable) {
		t.Fatalf("incorrect default gateway accepted: %v", err)
	}
}

func TestGuestRouteNonDefaultDestination(t *testing.T) {
	observed := guestRouteTestObservation()
	observed.destination = netip.MustParsePrefix("0.0.0.0/1")

	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		[]guestRouteObservation{observed},
	)

	if !errors.Is(err, errGuestDefaultRouteUnavailable) {
		t.Fatalf("nondefault route accepted: %v", err)
	}
}

func TestGuestRouteInactive(t *testing.T) {
	observed := guestRouteTestObservation()
	observed.active = false

	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		[]guestRouteObservation{observed},
	)

	if !errors.Is(err, errGuestDefaultRouteUnavailable) {
		t.Fatalf("inactive default route accepted: %v", err)
	}
}

func TestGuestRouteDirectDefault(t *testing.T) {
	observed := guestRouteTestObservation()
	observed.gateway = netip.IPv4Unspecified()
	observed.viaGateway = false

	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		[]guestRouteObservation{observed},
	)

	if !errors.Is(err, errGuestDefaultRouteUnavailable) {
		t.Fatalf("direct default route accepted as gateway route: %v", err)
	}
}

func TestGuestRouteRejectedDefault(t *testing.T) {
	observed := guestRouteTestObservation()
	observed.rejected = true

	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		[]guestRouteObservation{observed},
	)

	if !errors.Is(err, errGuestDefaultRouteUnavailable) {
		t.Fatalf("reject route accepted: %v", err)
	}
}

func TestGuestRouteInvalidSettings(t *testing.T) {
	cases := []struct {
		name    string
		gateway netip.Addr
	}{
		{
			name: "missing gateway",
		},
		{
			name:    "IPv6 gateway",
			gateway: netip.MustParseAddr("fe80::1"),
		},
		{
			name:    "unspecified gateway",
			gateway: netip.IPv4Unspecified(),
		},
		{
			name:    "multicast gateway",
			gateway: netip.MustParseAddr("224.0.0.1"),
		},
		{
			name:    "IPv4 mapped IPv6 gateway",
			gateway: netip.MustParseAddr("::ffff:192.168.127.1"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings := guestInterfaceTestSettings()
			settings.Gateway.Address = tc.gateway

			err := validateGuestRoute(
				settings,
				[]guestRouteObservation{
					guestRouteTestObservation(),
				},
			)

			if !errors.Is(err, errInvalidGuestRouteSettings) {
				t.Fatalf("invalid guest gateway accepted: %v", err)
			}
		})
	}
}

func TestGuestRouteMissingInterfaceSettings(t *testing.T) {
	settings := guestInterfaceTestSettings()
	settings.Interface = ""

	err := validateGuestRoute(
		settings,
		[]guestRouteObservation{
			guestRouteTestObservation(),
		},
	)

	if !errors.Is(err, errInvalidGuestRouteSettings) {
		t.Fatalf("missing interface settings accepted: %v", err)
	}
}

func TestGuestRouteInvalidObservation(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*guestRouteObservation)
	}{
		{
			name: "missing interface",
			mutate: func(route *guestRouteObservation) {
				route.interfaceName = ""
			},
		},
		{
			name: "invalid destination",
			mutate: func(route *guestRouteObservation) {
				route.destination = netip.Prefix{}
			},
		},
		{
			name: "IPv6 destination",
			mutate: func(route *guestRouteObservation) {
				route.destination = netip.MustParsePrefix("::/0")
			},
		},
		{
			name: "noncanonical destination",
			mutate: func(route *guestRouteObservation) {
				route.destination = netip.MustParsePrefix(
					"192.168.127.2/24",
				)
			},
		},
		{
			name: "invalid gateway",
			mutate: func(route *guestRouteObservation) {
				route.gateway = netip.Addr{}
			},
		},
		{
			name: "IPv6 gateway",
			mutate: func(route *guestRouteObservation) {
				route.gateway = netip.MustParseAddr("fe80::1")
			},
		},
		{
			name: "multicast gateway",
			mutate: func(route *guestRouteObservation) {
				route.gateway = netip.MustParseAddr("224.0.0.1")
			},
		},
		{
			name: "gateway flag without gateway address",
			mutate: func(route *guestRouteObservation) {
				route.gateway = netip.IPv4Unspecified()
			},
		},
		{
			name: "gateway address without gateway flag",
			mutate: func(route *guestRouteObservation) {
				route.viaGateway = false
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			invalid := guestRouteTestObservation()
			tc.mutate(&invalid)

			err := validateGuestRoute(
				guestInterfaceTestSettings(),
				[]guestRouteObservation{
					guestRouteTestObservation(),
					invalid,
				},
			)

			if !errors.Is(err, errGuestRouteObservationUnavailable) {
				t.Fatalf("invalid route observation accepted: %v", err)
			}
		})
	}
}
