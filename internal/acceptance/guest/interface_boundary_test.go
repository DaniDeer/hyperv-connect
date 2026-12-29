package guest

import (
	"errors"
	"net/netip"
	"slices"
	"testing"
)

func TestGuestInterfaceInvalidAddressBeforeMatch(t *testing.T) {
	observed := guestInterfaceTestObservation()

	observed.addresses = []netip.Prefix{
		{},
		netip.MustParsePrefix("192.168.127.2/24"),
	}

	err := validateGuestInterface(
		guestInterfaceTestSettings(),
		observed,
	)

	if !errors.Is(err, errGuestInterfaceUnavailable) {
		t.Fatalf("invalid preceding observation accepted: %v", err)
	}
}

func TestGuestInterfaceMultipleMatchingAddresses(t *testing.T) {
	observed := guestInterfaceTestObservation()

	observed.addresses = []netip.Prefix{
		netip.MustParsePrefix("192.168.127.2/24"),
		netip.MustParsePrefix("192.168.127.2/24"),
	}

	err := validateGuestInterface(
		guestInterfaceTestSettings(),
		observed,
	)

	if err != nil {
		t.Fatalf("duplicate matching address rejected: %v", err)
	}
}

func TestGuestInterfaceMaskedNetworkAddress(t *testing.T) {
	observed := guestInterfaceTestObservation()

	observed.addresses = []netip.Prefix{
		netip.MustParsePrefix("192.168.127.0/24"),
	}

	err := validateGuestInterface(
		guestInterfaceTestSettings(),
		observed,
	)

	if !errors.Is(err, errGuestAddressUnavailable) {
		t.Fatalf("network address accepted as exact guest address: %v", err)
	}
}

func TestGuestInterfaceCaseSensitiveIdentity(t *testing.T) {
	observed := guestInterfaceTestObservation()
	observed.name = "HVCONNECT0"

	err := validateGuestInterface(
		guestInterfaceTestSettings(),
		observed,
	)

	if !errors.Is(err, errGuestInterfaceUnavailable) {
		t.Fatalf("incorrect case-sensitive interface identity: %v", err)
	}
}

func TestGuestInterfaceObservationUnchanged(t *testing.T) {
	observed := guestInterfaceTestObservation()

	observed.addresses = []netip.Prefix{
		netip.MustParsePrefix("fe80::1234/64"),
		netip.MustParsePrefix("192.168.127.3/24"),
		netip.MustParsePrefix("192.168.127.2/24"),
	}

	before := slices.Clone(observed.addresses)

	err := validateGuestInterface(
		guestInterfaceTestSettings(),
		observed,
	)

	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(observed.addresses, before) {
		t.Fatal("interface validation modified observed addresses")
	}
}

func TestGuestInterfaceInvalidSettingsPrecedence(t *testing.T) {
	settings := guestInterfaceTestSettings()
	settings.Address = netip.Prefix{}

	err := validateGuestInterface(
		settings,
		guestInterfaceObservation{},
	)

	if !errors.Is(err, errInvalidGuestInterfaceSettings) {
		t.Fatalf("invalid settings not rejected before observation: %v", err)
	}
}
