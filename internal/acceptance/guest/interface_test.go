package guest

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func guestInterfaceTestSettings() profile.GuestNetworkProfile {
	return profile.GuestNetworkProfile{
		Interface: "hvconnect0",
		Address: netip.MustParsePrefix(
			"192.168.127.2/24",
		),
		Gateway: profile.GuestGatewayProfile{
			Address: netip.MustParseAddr("192.168.127.1"),
			Name:    "gateway.hyperv-connect.test",
		},
	}
}

func guestInterfaceTestObservation() guestInterfaceObservation {
	return guestInterfaceObservation{
		name:  "hvconnect0",
		index: 7,
		addresses: []netip.Prefix{
			netip.MustParsePrefix("192.168.127.2/24"),
		},
	}
}

func TestGuestInterfaceValid(t *testing.T) {
	err := validateGuestInterface(
		guestInterfaceTestSettings(),
		guestInterfaceTestObservation(),
	)

	if err != nil {
		t.Fatalf("valid guest interface rejected: %v", err)
	}
}

func TestGuestInterfaceAdditionalAddresses(t *testing.T) {
	observed := guestInterfaceTestObservation()

	observed.addresses = []netip.Prefix{
		netip.MustParsePrefix("fe80::1234/64"),
		netip.MustParsePrefix("192.168.127.3/24"),
		netip.MustParsePrefix("192.168.127.2/24"),
	}

	err := validateGuestInterface(
		guestInterfaceTestSettings(),
		observed,
	)

	if err != nil {
		t.Fatalf("additional addresses rejected: %v", err)
	}
}

func TestGuestInterfaceWrongName(t *testing.T) {
	observed := guestInterfaceTestObservation()
	observed.name = "eth0"

	err := validateGuestInterface(
		guestInterfaceTestSettings(),
		observed,
	)

	if !errors.Is(err, errGuestInterfaceUnavailable) {
		t.Fatalf("incorrect interface identity accepted: %v", err)
	}
}

func TestGuestInterfaceInvalidIndex(t *testing.T) {
	for _, index := range []int{0, -1} {
		observed := guestInterfaceTestObservation()
		observed.index = index

		err := validateGuestInterface(
			guestInterfaceTestSettings(),
			observed,
		)

		if !errors.Is(err, errGuestInterfaceUnavailable) {
			t.Fatalf("invalid interface index %d: %v", index, err)
		}
	}
}

func TestGuestInterfaceMissingAddress(t *testing.T) {
	observed := guestInterfaceTestObservation()
	observed.addresses = nil

	err := validateGuestInterface(
		guestInterfaceTestSettings(),
		observed,
	)

	if !errors.Is(err, errGuestAddressUnavailable) {
		t.Fatalf("missing guest address not rejected: %v", err)
	}
}

func TestGuestInterfaceWrongAddress(t *testing.T) {
	observed := guestInterfaceTestObservation()

	observed.addresses = []netip.Prefix{
		netip.MustParsePrefix("192.168.127.3/24"),
	}

	err := validateGuestInterface(
		guestInterfaceTestSettings(),
		observed,
	)

	if !errors.Is(err, errGuestAddressUnavailable) {
		t.Fatalf("different address in same subnet accepted: %v", err)
	}
}

func TestGuestInterfaceWrongPrefix(t *testing.T) {
	observed := guestInterfaceTestObservation()

	observed.addresses = []netip.Prefix{
		netip.MustParsePrefix("192.168.127.2/25"),
	}

	err := validateGuestInterface(
		guestInterfaceTestSettings(),
		observed,
	)

	if !errors.Is(err, errGuestAddressUnavailable) {
		t.Fatalf("incorrect prefix length accepted: %v", err)
	}
}

func TestGuestInterfaceIPv6Only(t *testing.T) {
	observed := guestInterfaceTestObservation()

	observed.addresses = []netip.Prefix{
		netip.MustParsePrefix("fe80::1234/64"),
		netip.MustParsePrefix("::ffff:192.168.127.2/120"),
	}

	err := validateGuestInterface(
		guestInterfaceTestSettings(),
		observed,
	)

	if !errors.Is(err, errGuestAddressUnavailable) {
		t.Fatalf("IPv6 address accepted as native IPv4: %v", err)
	}
}

func TestGuestInterfaceInvalidObservation(t *testing.T) {
	observed := guestInterfaceTestObservation()

	observed.addresses = []netip.Prefix{
		netip.MustParsePrefix("192.168.127.2/24"),
		{},
	}

	err := validateGuestInterface(
		guestInterfaceTestSettings(),
		observed,
	)

	if !errors.Is(err, errGuestInterfaceUnavailable) {
		t.Fatalf("invalid address observation accepted: %v", err)
	}
}

func TestGuestInterfaceInvalidSettings(t *testing.T) {
	cases := []struct {
		name   string
		prefix netip.Prefix
	}{
		{
			name: "missing prefix",
		},
		{
			name:   "IPv6 prefix",
			prefix: netip.MustParsePrefix("2001:db8::1/64"),
		},
		{
			name:   "unspecified address",
			prefix: netip.MustParsePrefix("0.0.0.0/24"),
		},
		{
			name:   "multicast address",
			prefix: netip.MustParsePrefix("224.0.0.1/24"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings := guestInterfaceTestSettings()
			settings.Address = tc.prefix

			err := validateGuestInterface(
				settings,
				guestInterfaceTestObservation(),
			)

			if !errors.Is(err, errInvalidGuestInterfaceSettings) {
				t.Fatalf("invalid guest settings accepted: %v", err)
			}
		})
	}
}

func TestGuestInterfaceMissingName(t *testing.T) {
	settings := guestInterfaceTestSettings()
	settings.Interface = ""

	err := validateGuestInterface(
		settings,
		guestInterfaceTestObservation(),
	)

	if !errors.Is(err, errInvalidGuestInterfaceSettings) {
		t.Fatalf("missing interface name accepted: %v", err)
	}
}
