package policy

import (
	"net/netip"
	"testing"
)

func TestDefaultDeny(t *testing.T) {
	var p Policy

	destination := netip.MustParseAddrPort("192.0.2.10:443")

	if p.AllowsTCP(destination) {
		t.Fatal("default policy allowed TCP")
	}

	if p.AllowsUDP(destination) {
		t.Fatal("default policy allowed UDP")
	}
}

func TestExplicitTCPOnly(t *testing.T) {
	// New() creates TCP-only authorization
	p, err := New("192.0.2.10:443")
	if err != nil {
		t.Fatal(err)
	}

	destination := netip.MustParseAddrPort("192.0.2.10:443")
	other := netip.MustParseAddrPort("192.0.2.11:443")

	// TCP authorized
	if !p.AllowsTCP(destination) {
		t.Fatal("TCP authorization failed")
	}

	// UDP NOT authorized (independent authorization)
	if p.AllowsUDP(destination) {
		t.Fatal("UDP should not be authorized with New()")
	}

	// Different destination rejected for both
	if p.AllowsTCP(other) {
		t.Fatal("TCP allowed different destination")
	}

	if p.AllowsUDP(other) {
		t.Fatal("UDP allowed different destination")
	}
}

func TestExplicitTCPAndUDP(t *testing.T) {
	// NewWithTCPAndUDP() creates independent TCP and UDP to same destination
	p, err := NewWithTCPAndUDP("192.0.2.10:443")
	if err != nil {
		t.Fatal(err)
	}

	destination := netip.MustParseAddrPort("192.0.2.10:443")

	// Both authorized
	if !p.AllowsTCP(destination) {
		t.Fatal("TCP should be authorized")
	}

	if !p.AllowsUDP(destination) {
		t.Fatal("UDP should be authorized")
	}
}

func TestIndependentProtocolAuthorization(t *testing.T) {
	// Create TCP-only policy
	p, err := New("192.0.2.10:443")
	if err != nil {
		t.Fatal(err)
	}

	destination := netip.MustParseAddrPort("192.0.2.10:443")

	// TCP authorized
	if !p.AllowsTCP(destination) {
		t.Fatal("TCP should be authorized")
	}

	// UDP NOT authorized (critical: TCP doesn't grant UDP)
	if p.AllowsUDP(destination) {
		t.Fatal("UDP must not be authorized when only TCP is allowed")
	}
}

func TestNegativeCasesWithValidation(t *testing.T) {
	p, err := New("192.0.2.10:443")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name        string
		destination string
	}{
		{"different address", "192.0.2.11:443"},
		{"different port", "192.0.2.10:80"},
		{"loopback", "127.0.0.1:443"},
		{"link local", "169.254.169.254:443"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			destination := netip.MustParseAddrPort(tt.destination)

			if p.AllowsTCP(destination) {
				t.Errorf("TCP allowed invalid destination: %v", tt.destination)
			}

			if p.AllowsUDP(destination) {
				t.Errorf("UDP allowed invalid destination: %v", tt.destination)
			}
		})
	}
}

func TestInvalidConfiguration(t *testing.T) {
	destinations := []string{
		"invalid",
		"example.test:443",
		"192.0.2.10",
		"192.0.2.10:0",
		"192.0.2.10:65536",
		"0.0.0.0:443",
		"127.0.0.1:443",
		"169.254.169.254:443",
		"224.0.0.1:443",
		"255.255.255.255:443",
		"[::1]:443",
		"[2001:db8::1]:443",
	}

	for _, destination := range destinations {
		t.Run(destination, func(t *testing.T) {
			if _, err := New(destination); err == nil {
				t.Fatal("invalid destination accepted")
			}
		})
	}
}

func TestEmptyConfiguration(t *testing.T) {
	p, err := New("")
	if err != nil {
		t.Fatal(err)
	}

	destination := netip.MustParseAddrPort("192.0.2.10:443")

	if p.AllowsTCP(destination) {
		t.Fatal("empty configuration allowed TCP")
	}

	if p.AllowsUDP(destination) {
		t.Fatal("empty configuration allowed UDP")
	}
}

func TestExplicitUDPOnly(t *testing.T) {
	p, err := NewWithUDP("", "192.0.2.10:53")
	if err != nil {
		t.Fatal(err)
	}

	destination := netip.MustParseAddrPort("192.0.2.10:53")
	other := netip.MustParseAddrPort("192.0.2.11:53")

	if !p.AllowsUDP(destination) {
		t.Fatal("UDP authorization failed")
	}

	if p.AllowsTCP(destination) {
		t.Fatal("UDP authorization must not grant TCP access")
	}

	if p.AllowsUDP(other) {
		t.Fatal("UDP allowed unauthorized destination")
	}
}

func TestIndependentProtocolDestinations(t *testing.T) {
	p, err := NewWithUDP(
		"192.0.2.10:443",
		"192.0.2.20:53",
	)
	if err != nil {
		t.Fatal(err)
	}

	tcp := netip.MustParseAddrPort("192.0.2.10:443")
	udp := netip.MustParseAddrPort("192.0.2.20:53")

	if !p.AllowsTCP(tcp) {
		t.Fatal("TCP authorization failed")
	}

	if !p.AllowsUDP(udp) {
		t.Fatal("UDP authorization failed")
	}

	if p.AllowsUDP(tcp) {
		t.Fatal("TCP destination incorrectly authorized for UDP")
	}

	if p.AllowsTCP(udp) {
		t.Fatal("UDP destination incorrectly authorized for TCP")
	}

	otherPort := netip.MustParseAddrPort("192.0.2.20:54")

	if p.AllowsUDP(otherPort) {
		t.Fatal("UDP allowed unauthorized port")
	}
}

func TestInvalidUDPConfiguration(t *testing.T) {
	destinations := []string{
		"invalid",
		"example.test:53",
		"192.0.2.10",
		"192.0.2.10:0",
		"192.0.2.10:65536",
		"0.0.0.0:53",
		"127.0.0.1:53",
		"169.254.169.254:53",
		"224.0.0.1:53",
		"255.255.255.255:53",
		"[::1]:53",
		"[2001:db8::1]:53",
	}

	tcp := netip.MustParseAddrPort("192.0.2.10:443")

	for _, destination := range destinations {
		t.Run(destination, func(t *testing.T) {
			p, err := NewWithUDP(
				tcp.String(),
				destination,
			)

			if err == nil {
				t.Fatal("invalid UDP destination accepted")
			}

			if p.AllowsTCP(tcp) {
				t.Fatal("invalid configuration retained TCP authorization")
			}

			if p != (Policy{}) {
				t.Fatal("invalid configuration did not return deny-all policy")
			}
		})
	}
}

func TestTCPDestination(t *testing.T) {
	tests := []struct {
		name        string
		destination string
		configured  bool
	}{
		{
			name:        "configured destination",
			destination: "192.0.2.10:443",
			configured:  true,
		},
		{
			name:       "deny all",
			configured: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := New(tt.destination)
			if err != nil {
				t.Fatal(err)
			}

			destination, configured := p.TCPDestination()

			if configured != tt.configured {
				t.Fatalf(
					"configured: got %v, want %v",
					configured,
					tt.configured,
				)
			}

			if !configured {
				if destination.IsValid() {
					t.Fatal("unexpected valid destination")
				}
				return
			}

			if destination.String() != tt.destination {
				t.Fatalf(
					"destination: got %s, want %s",
					destination,
					tt.destination,
				)
			}

			if !p.AllowsTCP(destination) {
				t.Fatal("configured destination denied")
			}
		})
	}
}
