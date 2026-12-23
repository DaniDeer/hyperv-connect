package profile

import (
	"fmt"
	"net/netip"
	"strings"
)

// GuestNetworkProfile contains managed guest network settings.
type GuestNetworkProfile struct {
	Interface string
	Address   netip.Prefix
	Gateway   GuestGatewayProfile
}

// GuestGatewayProfile contains the expected gateway identity.
type GuestGatewayProfile struct {
	Address netip.Addr
	Name    string
}

var (
	errGuestFields = fmt.Errorf(
		"%w: missing guest settings",
		ErrInvalidProfile,
	)

	errGuestNetwork = fmt.Errorf(
		"%w: invalid guest network settings",
		ErrInvalidProfile,
	)
)

// validateGuestNetwork validates declarative guest network settings.
func validateGuestNetwork(
	declared *declaredGuestNetwork,
) (GuestNetworkProfile, error) {
	if declared == nil || declared.Gateway == nil {
		return GuestNetworkProfile{}, errGuestFields
	}

	interfaceName := string(declared.Interface)
	if !validInterfaceName(interfaceName) {
		return GuestNetworkProfile{}, errGuestNetwork
	}

	address := string(declared.Address)

	prefix, err := netip.ParsePrefix(address)
	if err != nil ||
		prefix.String() != address ||
		!validAcceptanceIPv4(prefix.Addr()) {
		return GuestNetworkProfile{}, errGuestNetwork
	}

	gateway, ok := parseAcceptanceIPv4(
		string(declared.Gateway.Address),
	)

	if !ok ||
		!prefix.Contains(gateway) ||
		gateway == prefix.Addr() {
		return GuestNetworkProfile{}, errGuestNetwork
	}

	gatewayName := string(declared.Gateway.Name)
	if !validDNSName(gatewayName) {
		return GuestNetworkProfile{}, errGuestNetwork
	}

	return GuestNetworkProfile{
		Interface: interfaceName,
		Address:   prefix,
		Gateway: GuestGatewayProfile{
			Address: gateway,
			Name:    gatewayName,
		},
	}, nil
}

// validInterfaceName enforces the managed interface naming contract.
func validInterfaceName(value string) bool {
	if len(value) == 0 || len(value) > 15 {
		return false
	}

	for i := 0; i < len(value); i++ {
		character := value[i]

		if asciiAlphanumeric(character) || character == '_' {
			continue
		}

		if i == 0 {
			return false
		}

		switch character {
		case '-', '.':
		default:
			return false
		}
	}

	return true
}

// validAcceptanceIPv4 identifies supported acceptance IPv4 addresses.
func validAcceptanceIPv4(address netip.Addr) bool {
	return address.Is4() &&
		!address.IsUnspecified() &&
		!address.IsMulticast()
}

// parseAcceptanceIPv4 parses and validates an acceptance IPv4 address.
func parseAcceptanceIPv4(value string) (netip.Addr, bool) {
	address, err := netip.ParseAddr(value)

	if err != nil || !validAcceptanceIPv4(address) {
		return netip.Addr{}, false
	}

	return address, true
}

// validDNSName validates ASCII DNS labels and an optional root dot.
func validDNSName(value string) bool {
	name := strings.TrimSuffix(value, ".")

	if len(name) == 0 || len(name) > 253 {
		return false
	}

	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 {
			return false
		}

		if !asciiAlphanumeric(label[0]) ||
			!asciiAlphanumeric(label[len(label)-1]) {
			return false
		}

		for i := 0; i < len(label); i++ {
			if !asciiAlphanumeric(label[i]) && label[i] != '-' {
				return false
			}
		}
	}

	return true
}
