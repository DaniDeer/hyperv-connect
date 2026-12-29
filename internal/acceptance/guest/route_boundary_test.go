package guest

import (
	"errors"
	"net/netip"
	"slices"
	"testing"
)

func TestGuestRouteInvalidObservationBeforeMatch(t *testing.T) {
	invalid := guestRouteTestObservation()
	invalid.interfaceName = ""

	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		[]guestRouteObservation{
			invalid,
			guestRouteTestObservation(),
		},
	)

	if !errors.Is(err, errGuestRouteObservationUnavailable) {
		t.Fatalf("invalid preceding route accepted: %v", err)
	}
}

func TestGuestRouteInvalidUnrelatedObservation(t *testing.T) {
	invalid := guestRouteTestObservation()
	invalid.interfaceName = "eth0"
	invalid.destination = netip.Prefix{}

	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		[]guestRouteObservation{
			guestRouteTestObservation(),
			invalid,
		},
	)

	if !errors.Is(err, errGuestRouteObservationUnavailable) {
		t.Fatalf("invalid unrelated route accepted: %v", err)
	}
}

func TestGuestRouteMultipleMatchingRoutes(t *testing.T) {
	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		[]guestRouteObservation{
			guestRouteTestObservation(),
			guestRouteTestObservation(),
		},
	)

	if err != nil {
		t.Fatalf("multiple matching routes rejected: %v", err)
	}
}

func TestGuestRouteNoncanonicalDefaultDestination(t *testing.T) {
	observed := guestRouteTestObservation()

	observed.destination = netip.MustParsePrefix(
		"192.168.127.2/0",
	)

	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		[]guestRouteObservation{observed},
	)

	if !errors.Is(err, errGuestRouteObservationUnavailable) {
		t.Fatalf("noncanonical default destination accepted: %v", err)
	}
}

func TestGuestRouteMappedIPv6Destination(t *testing.T) {
	observed := guestRouteTestObservation()

	observed.destination = netip.MustParsePrefix(
		"::ffff:192.168.127.0/120",
	)

	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		[]guestRouteObservation{observed},
	)

	if !errors.Is(err, errGuestRouteObservationUnavailable) {
		t.Fatalf("IPv6 destination accepted as native IPv4: %v", err)
	}
}

func TestGuestRouteCaseSensitiveInterface(t *testing.T) {
	observed := guestRouteTestObservation()
	observed.interfaceName = "HVCONNECT0"

	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		[]guestRouteObservation{observed},
	)

	if !errors.Is(err, errGuestDefaultRouteUnavailable) {
		t.Fatalf("incorrect case-sensitive route identity: %v", err)
	}
}

func TestGuestRouteValidAlongsideRejectedRoute(t *testing.T) {
	rejected := guestRouteTestObservation()
	rejected.rejected = true

	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		[]guestRouteObservation{
			rejected,
			guestRouteTestObservation(),
		},
	)

	if err != nil {
		t.Fatalf("valid route alongside reject route not recognized: %v", err)
	}
}

func TestGuestRouteObservationUnchanged(t *testing.T) {
	direct := guestRouteTestObservation()

	direct.destination = netip.MustParsePrefix(
		"192.168.127.0/24",
	)

	direct.gateway = netip.IPv4Unspecified()
	direct.viaGateway = false

	observed := []guestRouteObservation{
		direct,
		guestRouteTestObservation(),
	}

	original := slices.Clone(observed)

	err := validateGuestRoute(
		guestInterfaceTestSettings(),
		observed,
	)

	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(observed, original) {
		t.Fatal("route validation modified observed routes")
	}
}

func TestGuestRouteInvalidSettingsPrecedence(t *testing.T) {
	settings := guestInterfaceTestSettings()
	settings.Gateway.Address = netip.Addr{}

	err := validateGuestRoute(
		settings,
		[]guestRouteObservation{
			{},
		},
	)

	if !errors.Is(err, errInvalidGuestRouteSettings) {
		t.Fatalf("invalid settings not rejected before observation: %v", err)
	}
}
