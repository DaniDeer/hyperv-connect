package guest

import (
	"errors"
	"net/netip"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

var (
	errInvalidGuestRouteSettings = errors.New(
		"invalid guest route settings",
	)

	errGuestRouteObservationUnavailable = errors.New(
		"guest route observation unavailable",
	)

	errGuestDefaultRouteUnavailable = errors.New(
		"expected guest default route unavailable",
	)
)

// guestRouteObservation represents an independently
// observed IPv4 route without transferring route ownership.
//
// Destination identifies the route's canonical network.
// An unspecified IPv4 gateway represents a direct route.
type guestRouteObservation struct {
	interfaceName string
	destination   netip.Prefix
	gateway       netip.Addr
	active        bool
	viaGateway    bool
	rejected      bool
}

// valid verifies the route's address families, canonical
// destination, and consistent gateway representation.
func (route guestRouteObservation) valid() bool {
	if route.interfaceName == "" ||
		!route.destination.IsValid() ||
		!route.destination.Addr().Is4() ||
		route.destination != route.destination.Masked() ||
		!route.gateway.Is4() ||
		route.gateway.IsMulticast() {
		return false
	}

	// A gateway route requires a specified gateway.
	// A direct route requires the unspecified IPv4 address.
	return route.viaGateway != route.gateway.IsUnspecified()
}

// validateGuestRoute verifies the existence of an active
// default route through the declared interface and gateway.
//
// It does not modify routes or establish routing preference.
func validateGuestRoute(
	settings profile.GuestNetworkProfile,
	observed []guestRouteObservation,
) error {
	gateway := settings.Gateway.Address

	if settings.Interface == "" ||
		!gateway.Is4() ||
		gateway.IsUnspecified() ||
		gateway.IsMulticast() {
		return errInvalidGuestRouteSettings
	}

	found := false

	for _, route := range observed {
		if !route.valid() {
			return errGuestRouteObservationUnavailable
		}

		if route.interfaceName == settings.Interface &&
			route.destination.Bits() == 0 &&
			route.gateway == gateway &&
			route.active &&
			route.viaGateway &&
			!route.rejected {
			found = true
		}
	}

	if !found {
		return errGuestDefaultRouteUnavailable
	}

	return nil
}
