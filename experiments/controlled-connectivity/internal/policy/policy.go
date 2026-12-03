package policy

import (
	"fmt"
	"net/netip"
)

// Policy permits at most one explicitly configured TCP destination.
// Its zero value denies all destinations.
type Policy struct {
	destination netip.AddrPort
}

// New creates a restrictive destination policy.
// An empty destination creates a deny-all policy.
func New(destination string) (Policy, error) {
	if destination == "" {
		return Policy{}, nil
	}

	addr, err := netip.ParseAddrPort(destination)
	if err != nil {
		return Policy{}, fmt.Errorf("invalid destination: %w", err)
	}

	ip := addr.Addr()

	if !ip.Is4() ||
		!ip.IsGlobalUnicast() ||
		ip.IsLoopback() ||
		ip.IsLinkLocalUnicast() ||
		addr.Port() == 0 {
		return Policy{}, fmt.Errorf("unsupported destination")
	}

	return Policy{
		destination: addr,
	}, nil
}

// AllowsTCP reports whether an exact TCP destination is permitted.
func (p Policy) AllowsTCP(destination netip.AddrPort) bool {
	return p.destination.IsValid() &&
		destination == p.destination
}

// AllowsUDP always denies external UDP traffic.
func (p Policy) AllowsUDP(_ netip.AddrPort) bool {
	return false
}
