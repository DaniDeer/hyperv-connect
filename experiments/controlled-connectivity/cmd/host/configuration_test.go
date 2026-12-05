package main

import (
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"github.com/Microsoft/go-winio/pkg/guid"
)

const testHostConfiguration = `
version: 1

connections:
  virtualMachines:
    - id: "11111111-1111-1111-1111-111111111111"
      policy: developer

    - id: "22222222-2222-2222-2222-222222222222"
      policy: restricted

policies:
  developer:
    tcp:
      default: allow
    udp:
      default: deny

  restricted:
    tcp:
      default: deny
      rules:
        - action: allow
          destination: 192.0.2.0/24
          ports: [443]
    udp:
      default: deny
`

func writeTestHostConfiguration(
	t *testing.T,
	document string,
) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.yaml")

	if err := os.WriteFile(
		path,
		[]byte(document),
		0600,
	); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestHostDeclarativeConfiguration(t *testing.T) {
	path := writeTestHostConfiguration(
		t,
		testHostConfiguration,
	)

	cfg, err := loadHostConfiguration(path, "", "")
	if err != nil {
		t.Fatal(err)
	}

	if !cfg.declarative {
		t.Fatal("expected declarative configuration")
	}

	if cfg.Count() != 2 {
		t.Fatalf("expected 2 VMs, got %d", cfg.Count())
	}

	tests := []struct {
		name        string
		vmID        string
		destination string
		authorized  bool
		allowed     bool
	}{
		{
			"developer profile",
			"11111111-1111-1111-1111-111111111111",
			"198.51.100.10:443",
			true,
			true,
		},
		{
			"restricted profile allowed",
			"22222222-2222-2222-2222-222222222222",
			"192.0.2.10:443",
			true,
			true,
		},
		{
			"restricted profile denied",
			"22222222-2222-2222-2222-222222222222",
			"192.0.2.10:80",
			true,
			false,
		},
		{
			"unknown VM",
			"33333333-3333-3333-3333-333333333333",
			"192.0.2.10:443",
			false,
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, err := guid.FromString(tt.vmID)
			if err != nil {
				t.Fatal(err)
			}

			p, authorized := cfg.PolicyForVM(id)

			if authorized != tt.authorized {
				t.Fatalf(
					"authorized: got %v, want %v",
					authorized,
					tt.authorized,
				)
			}

			destination := netip.MustParseAddrPort(
				tt.destination,
			)

			if got := p.AllowsTCP(destination); got != tt.allowed {
				t.Errorf(
					"TCP allowed: got %v, want %v",
					got,
					tt.allowed,
				)
			}

			if p.AllowsUDP(destination) {
				t.Fatal("unexpected UDP authorization")
			}
		})
	}
}

func TestHostLegacyConfiguration(t *testing.T) {
	const vmID = "11111111-1111-1111-1111-111111111111"

	cfg, err := loadHostConfiguration(
		"",
		vmID,
		"192.0.2.10:443",
	)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.declarative {
		t.Fatal("unexpected declarative configuration")
	}

	if cfg.Count() != 1 {
		t.Fatal("expected exactly one authorized VM")
	}

	id, err := guid.FromString(vmID)
	if err != nil {
		t.Fatal(err)
	}

	p, authorized := cfg.PolicyForVM(id)
	if !authorized {
		t.Fatal("configured VM denied")
	}

	if !p.AllowsTCP(
		netip.MustParseAddrPort("192.0.2.10:443"),
	) {
		t.Fatal("configured destination denied")
	}

	if p.AllowsTCP(
		netip.MustParseAddrPort("192.0.2.10:80"),
	) {
		t.Fatal("unexpected TCP authorization")
	}

	if _, authorized := cfg.PolicyForVM(guid.GUID{}); authorized {
		t.Fatal("zero VM ID authorized")
	}
}

func TestHostInvalidConfiguration(t *testing.T) {
	path := writeTestHostConfiguration(
		t,
		testHostConfiguration,
	)

	emptyPath := writeTestHostConfiguration(
		t,
		"version: 1\n",
	)

	tests := []struct {
		name        string
		path        string
		vmID        string
		destination string
	}{
		{
			name: "mixed configuration and VM ID",
			path: path,
			vmID: "11111111-1111-1111-1111-111111111111",
		},
		{
			name:        "mixed configuration and destination",
			path:        path,
			destination: "192.0.2.10:443",
		},
		{
			name: "no authorized VMs",
			path: emptyPath,
		},
		{
			name: "missing configuration file",
			path: filepath.Join(t.TempDir(), "missing.yaml"),
		},
		{
			name: "invalid legacy VM ID",
			vmID: "invalid",
		},
		{
			name: "zero legacy VM ID",
			vmID: "00000000-0000-0000-0000-000000000000",
		},
		{
			name:        "invalid legacy destination",
			vmID:        "11111111-1111-1111-1111-111111111111",
			destination: "invalid",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := loadHostConfiguration(
				tt.path,
				tt.vmID,
				tt.destination,
			)

			if err == nil {
				t.Fatal("invalid configuration accepted")
			}

			if cfg.Count() != 0 {
				t.Fatal("invalid configuration retained VM assignments")
			}
		})
	}
}
