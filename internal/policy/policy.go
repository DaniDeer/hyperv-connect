package policy

import (
	"fmt"
	"net/netip"
)

// Policy contains immutable, validated network rules.
// Its zero value denies all external connections.
type Policy struct {
	rules *NetworkRules
}

// NewFromRules creates a validated network policy.
func NewFromRules(rules NetworkRules) (Policy, error) {
	if err := rules.Validate(); err != nil {
		return Policy{}, err
	}

	return Policy{
		rules: &NetworkRules{
			TCP: rules.TCP.clone(),
			UDP: rules.UDP.clone(),
			DNS: rules.DNS,
		},
	}, nil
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

	return NewFromRules(NetworkRules{
		TCP: exactDestinationRules(tcp),
		UDP: exactDestinationRules(udp),
	})
}

// exactDestinationRules converts a legacy destination
// into the generic network rule representation.
func exactDestinationRules(
	destination netip.AddrPort,
) ProtocolRules {
	rules := ProtocolRules{
		Default: Deny,
	}

	if destination.IsValid() {
		rules.Rules = []Rule{
			{
				Action: Allow,
				Destination: netip.PrefixFrom(
					destination.Addr(),
					32,
				),
				Ports: []PortRange{
					{
						From: destination.Port(),
						To:   destination.Port(),
					},
				},
			},
		}
	}

	return rules
}

// parseDestination validates a legacy IPv4 destination.
// An empty value represents deny-all.
func parseDestination(
	destination string,
) (netip.AddrPort, error) {
	if destination == "" {
		return netip.AddrPort{}, nil
	}

	addr, err := netip.ParseAddrPort(destination)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf(
			"invalid destination: %w",
			err,
		)
	}

	if !validDestination(addr) {
		return netip.AddrPort{}, fmt.Errorf(
			"unsupported destination",
		)
	}

	return addr, nil
}

// AllowsTCP reports whether the TCP destination is allowed.
func (p Policy) AllowsTCP(destination netip.AddrPort) bool {
	return p.rules != nil &&
		p.rules.TCP.allows(destination)
}

// AllowsUDP reports whether the UDP destination is allowed.
func (p Policy) AllowsUDP(destination netip.AddrPort) bool {
	return p.rules != nil &&
		p.rules.UDP.allows(destination)
}

// DNSResolver returns the configured DNS resolution mode.
// External resolution is disabled by default.
func (p Policy) DNSResolver() DNSResolver {
	if p.rules == nil || p.rules.DNS == "" {
		return DNSResolverDisabled
	}

	return p.rules.DNS
}
