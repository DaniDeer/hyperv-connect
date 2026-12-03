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

func TestExplicitDestination(t *testing.T) {
	p, err := New("192.0.2.10:443")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name        string
		destination string
		allowed     bool
	}{
		{
			"exact destination",
			"192.0.2.10:443",
			true,
		},
		{
			"different address",
			"192.0.2.11:443",
			false,
		},
		{
			"different port",
			"192.0.2.10:80",
			false,
		},
		{
			"loopback",
			"127.0.0.1:443",
			false,
		},
		{
			"link local",
			"169.254.169.254:443",
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			destination := netip.MustParseAddrPort(
				tt.destination,
			)

			if got := p.AllowsTCP(destination); got != tt.allowed {
				t.Errorf(
					"AllowsTCP() = %v, want %v",
					got,
					tt.allowed,
				)
			}

			if p.AllowsUDP(destination) {
				t.Error("UDP must always be denied")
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
