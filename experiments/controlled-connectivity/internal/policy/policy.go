package policy

import (
	"fmt"
	"net/netip"
)

// Policy permits access to explicitly configured TCP and
// UDP destinations independently.
//
// Its zero value denies all destinations.
type Policy struct {
	tcpDestination netip.AddrPort
	udpDestination netip.AddrPort
}

// New creates a TCP-only destination policy.
func New(destination string) (Policy, error) {
	return NewWithUDP(destination, "")
}

// NewWithTCPAndUDP explicitly authorizes both protocols
// for the same destination.
func NewWithTCPAndUDP(destination string) (Policy, error) {
	return NewWithUDP(destination, destination)
}

// NewWithUDP creates independent TCP and UDP authorization
// rules. Empty destinations deny the respective protocol.
func NewWithUDP(
	tcpDestination string,
	udpDestination string,
) (Policy, error) {
	tcp, err := parseDestination(tcpDestination)
	if err != nil {
		return Policy{}, fmt.Errorf("TCP policy: %w", err)
	}

	udp, err := parseDestination(udpDestination)
	if err != nil {
		return Policy{}, fmt.Errorf("UDP policy: %w", err)
	}

	return Policy{
		tcpDestination: tcp,
		udpDestination: udp,
	}, nil
}

// parseDestination validates an explicitly configured
// IPv4 destination. An empty value represents deny-all.
func parseDestination(
	destination string,
) (netip.AddrPort, error) {
	if destination == "" {
		return netip.AddrPort{}, nil
	}

	addr, err := netip.ParseAddrPort(destination)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf(
			"invalid destination: %w", err,
		)
	}

	ip := addr.Addr()

	if !ip.Is4() ||
		!ip.IsGlobalUnicast() ||
		ip.IsLoopback() ||
		ip.IsLinkLocalUnicast() ||
		addr.Port() == 0 {
		return netip.AddrPort{}, fmt.Errorf(
			"unsupported destination",
		)
	}

	return addr, nil
}

// AllowsTCP reports whether an exact TCP destination
// is explicitly authorized.
func (p Policy) AllowsTCP(destination netip.AddrPort) bool {
	return p.tcpDestination.IsValid() &&
		destination == p.tcpDestination
}

// AllowsUDP reports whether an exact UDP destination
// is explicitly authorized.
func (p Policy) AllowsUDP(destination netip.AddrPort) bool {
	return p.udpDestination.IsValid() &&
		destination == p.udpDestination
}

// TCPDestination returns the explicitly authorized TCP destination.
// The second return value indicates whether a destination is configured.
func (p Policy) TCPDestination() (netip.AddrPort, bool) {
	return p.tcpDestination, p.tcpDestination.IsValid()
}
