package policy

import (
	"fmt"
	"net/netip"
)

// Action defines the decision of a network rule.
type Action string

const (
	Deny  Action = "deny"
	Allow Action = "allow"
)

// PortRange represents an inclusive destination port range.
type PortRange struct {
	From uint16
	To   uint16
}

// Rule describes an IPv4 destination network and its ports.
type Rule struct {
	Action      Action
	Destination netip.Prefix
	Ports       []PortRange
}

// ProtocolRules contains the rules for a single protocol.
type ProtocolRules struct {
	Default Action
	Rules   []Rule
}

// DNSResolver defines the available DNS resolution modes.
type DNSResolver string

const (
	DNSResolverDisabled DNSResolver = "disabled"
	DNSResolverHost     DNSResolver = "host"
)

// NetworkRules defines independent TCP, UDP, and DNS policies.
type NetworkRules struct {
	TCP ProtocolRules
	UDP ProtocolRules
	DNS DNSResolver
}

// validateAction rejects unsupported policy actions.
func validateAction(action Action) error {
	switch action {
	case Allow, Deny:
		return nil
	default:
		return fmt.Errorf(
			"invalid policy action: %q",
			action,
		)
	}
}

// validate checks a port range.
func (p PortRange) validate() error {
	if p.From == 0 || p.To == 0 || p.From > p.To {
		return fmt.Errorf(
			"invalid port range: %d-%d",
			p.From,
			p.To,
		)
	}

	return nil
}

// matches reports whether the port is within the range.
func (p PortRange) matches(port uint16) bool {
	return port >= p.From && port <= p.To
}

// validate checks a destination rule.
func (r Rule) validate() error {
	if err := validateAction(r.Action); err != nil {
		return err
	}

	if !r.Destination.IsValid() ||
		!r.Destination.Addr().Is4() {
		return fmt.Errorf(
			"invalid IPv4 prefix: %s",
			r.Destination,
		)
	}

	if r.Destination != r.Destination.Masked() {
		return fmt.Errorf(
			"destination prefix contains host bits: %s",
			r.Destination,
		)
	}

	for _, ports := range r.Ports {
		if err := ports.validate(); err != nil {
			return err
		}
	}

	return nil
}

// matches reports whether a rule matches a destination.
// An empty port list matches all valid destination ports.
func (r Rule) matches(destination netip.AddrPort) bool {
	if !r.Destination.Contains(destination.Addr()) {
		return false
	}

	if len(r.Ports) == 0 {
		return true
	}

	for _, ports := range r.Ports {
		if ports.matches(destination.Port()) {
			return true
		}
	}

	return false
}

// validate checks a complete protocol policy.
func (p ProtocolRules) validate() error {
	if p.Default != "" {
		if err := validateAction(p.Default); err != nil {
			return fmt.Errorf("default action: %w", err)
		}
	}

	for i, rule := range p.Rules {
		if err := rule.validate(); err != nil {
			return fmt.Errorf(
				"rule %d: %w",
				i+1,
				err,
			)
		}
	}

	return nil
}

// Validate checks the complete network configuration.
func (n NetworkRules) Validate() error {
	switch n.DNS {
	case "", DNSResolverDisabled, DNSResolverHost:
		// Supported DNS resolution modes.
	default:
		return fmt.Errorf(
			"invalid DNS resolver: %q",
			n.DNS,
		)
	}

	if err := n.TCP.validate(); err != nil {
		return fmt.Errorf("TCP policy: %w", err)
	}

	if err := n.UDP.validate(); err != nil {
		return fmt.Errorf("UDP policy: %w", err)
	}

	return nil
}

// validDestination reports whether a destination is supported
// by the current IPv4 unicast transport.
func validDestination(destination netip.AddrPort) bool {
	ip := destination.Addr()

	return destination.IsValid() &&
		ip.Is4() &&
		ip.IsGlobalUnicast() &&
		!ip.IsLoopback() &&
		!ip.IsLinkLocalUnicast() &&
		destination.Port() != 0
}

// allows evaluates a destination against the configured rules.
// Explicit deny rules take precedence over allow rules.
func (p ProtocolRules) allows(destination netip.AddrPort) bool {
	if !validDestination(destination) {
		return false
	}

	allowed := p.Default == Allow

	for _, rule := range p.Rules {
		if !rule.matches(destination) {
			continue
		}

		switch rule.Action {
		case Deny:
			return false

		case Allow:
			allowed = true

		default:
			return false
		}
	}

	return allowed
}

// clone creates an independent copy of the protocol rules.
func (p ProtocolRules) clone() ProtocolRules {
	result := ProtocolRules{
		Default: p.Default,
		Rules:   make([]Rule, len(p.Rules)),
	}

	for i, rule := range p.Rules {
		result.Rules[i] = Rule{
			Action:      rule.Action,
			Destination: rule.Destination,
			Ports:       append([]PortRange(nil), rule.Ports...),
		}
	}

	return result
}
