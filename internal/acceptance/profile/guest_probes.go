package profile

import (
	"fmt"
	"net/netip"
)

// GuestProbesProfile contains guest network probe settings.
type GuestProbesProfile struct {
	DNS GuestDNSProfile
	TCP GuestTCPProfile
	UDP GuestUDPProfile
}

// GuestDNSProfile contains expected DNS probe settings.
type GuestDNSProfile struct {
	FQDN          string
	ExpectedIPv4  netip.Addr
	ExpectedRCode uint8
}

// GuestTCPProfile contains authorized and denied TCP probe endpoints.
type GuestTCPProfile struct {
	Allowed [2]netip.AddrPort
	Denied  netip.AddrPort
}

// GuestUDPProfile contains UDP probe endpoints.
type GuestUDPProfile struct {
	Echo    netip.AddrPort
	Allowed netip.AddrPort
	Denied  netip.AddrPort
}

var (
	errGuestDNS = fmt.Errorf(
		"%w: invalid guest DNS settings",
		ErrInvalidProfile,
	)

	errGuestTCP = fmt.Errorf(
		"%w: invalid guest TCP settings",
		ErrInvalidProfile,
	)

	errGuestUDP = fmt.Errorf(
		"%w: invalid guest UDP settings",
		ErrInvalidProfile,
	)
)

// validateGuestProbes validates the declared network probe settings.
func validateGuestProbes(
	declared *declaredGuestProbes,
) (GuestProbesProfile, error) {
	if declared == nil ||
		declared.DNS == nil ||
		declared.TCP == nil ||
		declared.UDP == nil {
		return GuestProbesProfile{}, errGuestFields
	}

	dns, err := validateGuestDNS(declared.DNS)
	if err != nil {
		return GuestProbesProfile{}, err
	}

	tcp, err := validateGuestTCP(declared.TCP)
	if err != nil {
		return GuestProbesProfile{}, err
	}

	udp, err := validateGuestUDP(declared.UDP)
	if err != nil {
		return GuestProbesProfile{}, err
	}

	return GuestProbesProfile{
		DNS: dns,
		TCP: tcp,
		UDP: udp,
	}, nil
}

func validateGuestDNS(declared *declaredDNS) (GuestDNSProfile, error) {
	name := string(declared.FQDN)
	if !validDNSName(name) {
		return GuestDNSProfile{}, errGuestDNS
	}

	address, ok := parseAcceptanceIPv4(string(declared.ExpectedIPv4))
	if !ok {
		return GuestDNSProfile{}, errGuestDNS
	}

	if declared.ExpectedRCode == nil ||
		*declared.ExpectedRCode < 0 ||
		*declared.ExpectedRCode > 15 {
		return GuestDNSProfile{}, errGuestDNS
	}

	return GuestDNSProfile{
		FQDN:          name,
		ExpectedIPv4:  address,
		ExpectedRCode: uint8(*declared.ExpectedRCode),
	}, nil
}

func validateGuestTCP(declared *declaredTCP) (GuestTCPProfile, error) {
	if len(declared.Allowed) != 2 {
		return GuestTCPProfile{}, errGuestTCP
	}

	var allowed [2]netip.AddrPort

	for i, value := range declared.Allowed {
		endpoint, ok := parseIPv4Endpoint(string(value))
		if !ok {
			return GuestTCPProfile{}, errGuestTCP
		}

		allowed[i] = endpoint
	}

	denied, ok := parseIPv4Endpoint(string(declared.Denied))

	if !ok ||
		allowed[0] == allowed[1] ||
		denied == allowed[0] ||
		denied == allowed[1] {
		return GuestTCPProfile{}, errGuestTCP
	}

	return GuestTCPProfile{
		Allowed: allowed,
		Denied:  denied,
	}, nil
}

func validateGuestUDP(declared *declaredUDP) (GuestUDPProfile, error) {
	echo, ok := parseIPv4Endpoint(string(declared.Echo))
	if !ok {
		return GuestUDPProfile{}, errGuestUDP
	}

	allowed, ok := parseIPv4Endpoint(string(declared.Allowed))
	if !ok {
		return GuestUDPProfile{}, errGuestUDP
	}

	denied, ok := parseIPv4Endpoint(string(declared.Denied))
	if !ok || denied == allowed {
		return GuestUDPProfile{}, errGuestUDP
	}

	return GuestUDPProfile{
		Echo:    echo,
		Allowed: allowed,
		Denied:  denied,
	}, nil
}

// parseIPv4Endpoint validates an IPv4 address and nonzero port.
func parseIPv4Endpoint(value string) (netip.AddrPort, bool) {
	endpoint, err := netip.ParseAddrPort(value)

	if err != nil ||
		!endpoint.Addr().Is4() ||
		endpoint.Port() == 0 {
		return netip.AddrPort{}, false
	}

	return endpoint, true
}
