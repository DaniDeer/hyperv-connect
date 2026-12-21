package main

import (
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"
)

func TestHostDeclarativeResourceSettings(t *testing.T) {
	document := testutil.HostConfiguration + `
resources:
  tcp:
    maxActiveSessions: 3
    maxInFlight: 7
  udp:
    maxActiveFlows: 5
  http:
    maxConnections: 4
  dns:
    maxTCPConnections: 6
    maxUDPRequests: 9
    maxConcurrentLookups: 2
`

	path := writeTestHostConfiguration(t, document)

	cfg, err := loadHostConfiguration(path, "", "")
	if err != nil {
		t.Fatal(err)
	}

	s := cfg.Resources()

	if s.TCPMaxActiveSessions() != 3 ||
		s.TCPMaxInFlight() != 7 ||
		s.UDPMaxActiveFlows() != 5 ||
		s.HTTPMaxConnections() != 4 ||
		s.DNSMaxTCPConnections() != 6 ||
		s.DNSMaxUDPRequests() != 9 ||
		s.DNSMaxConcurrentLookups() != 2 {
		t.Fatalf("unexpected resource settings: %+v", s)
	}

	if cfg.Count() != 2 {
		t.Fatal("resource configuration changed VM assignments")
	}
}

func TestHostLegacyResourceSettings(t *testing.T) {
	cfg, err := loadHostConfiguration(
		"",
		"11111111-1111-1111-1111-111111111111",
		"192.0.2.10:443",
	)
	if err != nil {
		t.Fatal(err)
	}

	s := cfg.Resources()

	if s.TCPMaxActiveSessions() != 8 ||
		s.TCPMaxInFlight() != 32 ||
		s.UDPMaxActiveFlows() != 32 ||
		s.HTTPMaxConnections() != 16 ||
		s.DNSMaxTCPConnections() != 16 ||
		s.DNSMaxUDPRequests() != 32 ||
		s.DNSMaxConcurrentLookups() != 32 {
		t.Fatalf("unexpected legacy resource defaults: %+v", s)
	}
}

func TestHostRejectInvalidResourceSettings(t *testing.T) {
	document := testutil.HostConfiguration + `
resources:
  tcp:
    maxActiveSessions: 0
`

	path := writeTestHostConfiguration(t, document)

	if _, err := loadHostConfiguration(path, "", ""); err == nil {
		t.Fatal("accepted invalid resource configuration")
	}
}
