package guest

import (
	"errors"
	"net/netip"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

var (
	errInvalidGuestInterfaceSettings = errors.New(
		"invalid guest interface settings",
	)

	errGuestInterfaceUnavailable = errors.New(
		"guest interface unavailable",
	)

	errGuestAddressUnavailable = errors.New(
		"expected guest IPv4 address unavailable",
	)
)

// guestInterfaceObservation contains the independently
// observed identity and addresses of one network interface.
//
// Observation does not establish ownership of the interface.
type guestInterfaceObservation struct {
	name      string
	index     int
	addresses []netip.Prefix
}

// validateGuestInterface verifies the declared interface
// identity and exact IPv4 prefix without changing the
// observed network configuration.
func validateGuestInterface(
	settings profile.GuestNetworkProfile,
	observed guestInterfaceObservation,
) error {
	expected := settings.Address
	address := expected.Addr()

	if settings.Interface == "" ||
		!expected.IsValid() ||
		!address.Is4() ||
		address.IsUnspecified() ||
		address.IsMulticast() {
		return errInvalidGuestInterfaceSettings
	}

	if observed.name != settings.Interface ||
		observed.index <= 0 {
		return errGuestInterfaceUnavailable
	}

	found := false

	for _, candidate := range observed.addresses {
		if !candidate.IsValid() {
			return errGuestInterfaceUnavailable
		}

		if candidate == expected {
			found = true
		}
	}

	if !found {
		return errGuestAddressUnavailable
	}

	return nil
}
