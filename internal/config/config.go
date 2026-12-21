package config

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/DaniDeer/hyperv-connect/internal/policy"
)

const CurrentVersion = 1

// Config defines the declarative hyperv-connect configuration.
type Config struct {
	Version     int                      `yaml:"version"`
	Connections ConnectionConfig         `yaml:"connections"`
	Policies    map[string]NetworkConfig `yaml:"policies"`
	Telemetry   TelemetryConfig          `yaml:"telemetry"`
	Resources   ResourceConfig           `yaml:"resources"`
}

// NetworkConfig defines independent TCP, UDP and DNS policies.
type NetworkConfig struct {
	TCP ProtocolConfig `yaml:"tcp"`
	UDP ProtocolConfig `yaml:"udp"`
	DNS DNSConfig      `yaml:"dns"`
}

// DNSConfig defines the DNS resolution mode.
type DNSConfig struct {
	Resolver policy.DNSResolver `yaml:"resolver"`
}

// ConnectionConfig defines explicitly configured virtual machines.
type ConnectionConfig struct {
	VirtualMachines []VirtualMachineConfig `yaml:"virtualMachines"`
}

// VirtualMachineConfig assigns a network policy to a virtual machine.
type VirtualMachineConfig struct {
	ID     string `yaml:"id"`
	Policy string `yaml:"policy"`
}

// ProtocolConfig defines the default action and destination rules.
type ProtocolConfig struct {
	Default policy.Action `yaml:"default"`
	Rules   []RuleConfig  `yaml:"rules"`
}

// RuleConfig defines a destination rule.
type RuleConfig struct {
	Action      policy.Action `yaml:"action"`
	Destination string        `yaml:"destination"`
	Ports       []string      `yaml:"ports"`
}

// Compile validates and compiles a reusable network policy.
func (c NetworkConfig) Compile() (policy.Policy, error) {
	tcp, err := c.TCP.compile()
	if err != nil {
		return policy.Policy{}, fmt.Errorf(
			"TCP policy: %w",
			err,
		)
	}

	udp, err := c.UDP.compile()
	if err != nil {
		return policy.Policy{}, fmt.Errorf(
			"UDP policy: %w",
			err,
		)
	}

	return policy.NewFromRules(policy.NetworkRules{
		TCP: tcp,
		UDP: udp,
		DNS: c.DNS.Resolver,
	})
}

// compile converts protocol configuration into network rules.
func (c ProtocolConfig) compile() (policy.ProtocolRules, error) {
	result := policy.ProtocolRules{
		Default: c.Default,
	}

	for i, entry := range c.Rules {
		rule, err := entry.compile()
		if err != nil {
			return policy.ProtocolRules{}, fmt.Errorf(
				"rule %d: %w",
				i+1,
				err,
			)
		}

		result.Rules = append(result.Rules, rule)
	}

	return result, nil
}

// compile converts a destination configuration into a policy rule.
func (c RuleConfig) compile() (policy.Rule, error) {
	destination, err := parsePrefix(c.Destination)
	if err != nil {
		return policy.Rule{}, err
	}

	result := policy.Rule{
		Action:      c.Action,
		Destination: destination,
	}

	for _, value := range c.Ports {
		ports, err := parsePortRange(value)
		if err != nil {
			return policy.Rule{}, err
		}

		result.Ports = append(result.Ports, ports)
	}

	return result, nil
}

// parsePrefix accepts either an IPv4 address or a CIDR prefix.
func parsePrefix(value string) (netip.Prefix, error) {
	if address, err := netip.ParseAddr(value); err == nil {
		if !address.Is4() {
			return netip.Prefix{}, fmt.Errorf(
				"unsupported address: %q",
				value,
			)
		}

		return netip.PrefixFrom(address, 32), nil
	}

	prefix, err := netip.ParsePrefix(value)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf(
			"invalid destination: %q",
			value,
		)
	}

	return prefix, nil
}

// parsePortRange accepts a single port or an inclusive port range.
func parsePortRange(value string) (policy.PortRange, error) {
	from, to, isRange := strings.Cut(value, "-")

	if !isRange {
		to = from
	}

	start, err := strconv.ParseUint(from, 10, 16)
	if err != nil || start == 0 {
		return policy.PortRange{}, fmt.Errorf(
			"invalid port range: %q",
			value,
		)
	}

	end, err := strconv.ParseUint(to, 10, 16)
	if err != nil || end == 0 || start > end {
		return policy.PortRange{}, fmt.Errorf(
			"invalid port range: %q",
			value,
		)
	}

	return policy.PortRange{
		From: uint16(start),
		To:   uint16(end),
	}, nil
}
