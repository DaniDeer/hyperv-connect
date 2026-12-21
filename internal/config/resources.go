package config

import (
	"fmt"

	"go.yaml.in/yaml/v3"
)

const (
	DefaultTCPMaxActiveSessions = 8
	DefaultTCPMaxInFlight       = 32
	DefaultUDPMaxActiveFlows    = 32
	DefaultHTTPMaxConnections   = 16
	DefaultDNSMaxTCPConnections = 16
	DefaultDNSMaxUDPRequests    = 32
	DefaultDNSMaxLookups        = 32
)

const (
	maxTCPActiveSessions = 128
	maxTCPInFlight       = 256
	maxUDPActiveFlows    = 512
	maxHTTPConnections   = 128
	maxDNSTCPConnections = 128
	maxDNSUDPRequests    = 256
	maxDNSLookups        = 128
)

// ResourceLimit represents an explicitly configured integer limit.
type ResourceLimit int

// UnmarshalYAML rejects implicit conversions from non-integer values.
func (v *ResourceLimit) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!int" {
		return fmt.Errorf("resource limit must be an integer")
	}

	var value int

	if err := node.Decode(&value); err != nil {
		return fmt.Errorf("decode resource limit: %w", err)
	}

	*v = ResourceLimit(value)

	return nil
}

// ResourceConfig defines per-runtime resource limits.
type ResourceConfig struct {
	TCP  TCPResourceConfig  `yaml:"tcp"`
	UDP  UDPResourceConfig  `yaml:"udp"`
	HTTP HTTPResourceConfig `yaml:"http"`
	DNS  DNSResourceConfig  `yaml:"dns"`
}

// TCPResourceConfig controls external TCP forwarding capacity.
type TCPResourceConfig struct {
	MaxActiveSessions *ResourceLimit `yaml:"maxActiveSessions"`
	MaxInFlight       *ResourceLimit `yaml:"maxInFlight"`
}

// UDPResourceConfig controls external UDP forwarding capacity.
type UDPResourceConfig struct {
	MaxActiveFlows *ResourceLimit `yaml:"maxActiveFlows"`
}

// HTTPResourceConfig controls local HTTP connection capacity.
type HTTPResourceConfig struct {
	MaxConnections *ResourceLimit `yaml:"maxConnections"`
}

// DNSResourceConfig controls local DNS processing capacity.
type DNSResourceConfig struct {
	MaxTCPConnections    *ResourceLimit `yaml:"maxTCPConnections"`
	MaxUDPRequests       *ResourceLimit `yaml:"maxUDPRequests"`
	MaxConcurrentLookups *ResourceLimit `yaml:"maxConcurrentLookups"`
}

// ResourceSettings contains validated per-runtime resource limits.
//
// Its zero value provides the default resource configuration.
type ResourceSettings struct {
	tcpActiveSessions int
	tcpInFlight       int
	udpActiveFlows    int
	httpConnections   int
	dnsTCPConnections int
	dnsUDPRequests    int
	dnsLookups        int
}

func (s ResourceSettings) TCPMaxActiveSessions() int {
	return resourceDefault(s.tcpActiveSessions, DefaultTCPMaxActiveSessions)
}

func (s ResourceSettings) TCPMaxInFlight() int {
	return resourceDefault(s.tcpInFlight, DefaultTCPMaxInFlight)
}

func (s ResourceSettings) UDPMaxActiveFlows() int {
	return resourceDefault(s.udpActiveFlows, DefaultUDPMaxActiveFlows)
}

func (s ResourceSettings) HTTPMaxConnections() int {
	return resourceDefault(s.httpConnections, DefaultHTTPMaxConnections)
}

func (s ResourceSettings) DNSMaxTCPConnections() int {
	return resourceDefault(s.dnsTCPConnections, DefaultDNSMaxTCPConnections)
}

func (s ResourceSettings) DNSMaxUDPRequests() int {
	return resourceDefault(s.dnsUDPRequests, DefaultDNSMaxUDPRequests)
}

func (s ResourceSettings) DNSMaxConcurrentLookups() int {
	return resourceDefault(s.dnsLookups, DefaultDNSMaxLookups)
}

func resourceDefault(value, fallback int) int {
	if value == 0 {
		return fallback
	}

	return value
}

// Compile validates resource configuration without acquiring resources.
func (c ResourceConfig) Compile() (ResourceSettings, error) {
	var settings ResourceSettings

	limits := []struct {
		name    string
		value   *ResourceLimit
		maximum int
		target  *int
	}{
		{
			"tcp.maxActiveSessions",
			c.TCP.MaxActiveSessions,
			maxTCPActiveSessions,
			&settings.tcpActiveSessions,
		},
		{
			"tcp.maxInFlight",
			c.TCP.MaxInFlight,
			maxTCPInFlight,
			&settings.tcpInFlight,
		},
		{
			"udp.maxActiveFlows",
			c.UDP.MaxActiveFlows,
			maxUDPActiveFlows,
			&settings.udpActiveFlows,
		},
		{
			"http.maxConnections",
			c.HTTP.MaxConnections,
			maxHTTPConnections,
			&settings.httpConnections,
		},
		{
			"dns.maxTCPConnections",
			c.DNS.MaxTCPConnections,
			maxDNSTCPConnections,
			&settings.dnsTCPConnections,
		},
		{
			"dns.maxUDPRequests",
			c.DNS.MaxUDPRequests,
			maxDNSUDPRequests,
			&settings.dnsUDPRequests,
		},
		{
			"dns.maxConcurrentLookups",
			c.DNS.MaxConcurrentLookups,
			maxDNSLookups,
			&settings.dnsLookups,
		},
	}

	for _, limit := range limits {
		if limit.value == nil {
			continue
		}

		value := int(*limit.value)

		if value < 1 || value > limit.maximum {
			return ResourceSettings{}, fmt.Errorf(
				"%s must be between 1 and %d",
				limit.name,
				limit.maximum,
			)
		}

		*limit.target = value
	}

	return settings, nil
}
