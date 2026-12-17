package config

import (
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/policy"

	"github.com/Microsoft/go-winio/pkg/guid"
)

const testVMID = "11111111-1111-1111-1111-111111111111"

const testConfigurationPrefix = `
version: 1

connections:
  virtualMachines:
    - id: "11111111-1111-1111-1111-111111111111"
      policy: test

policies:
  test:
`

func testAssignedPolicy(
	t *testing.T,
	assignments Assignments,
) policy.Policy {
	t.Helper()

	id, err := guid.FromString(testVMID)
	if err != nil {
		t.Fatal(err)
	}

	p, authorized := assignments.PolicyForVM(id)
	if !authorized {
		t.Fatal("configured VM is not authorized")
	}

	return p
}

func TestDecodeRestrictivePolicy(t *testing.T) {
	document := testConfigurationPrefix + `
    tcp:
      default: deny
      rules:
        - action: allow
          destination: 192.0.2.0/24
          ports:
            - 443
            - 8000-8100
        - action: deny
          destination: 192.0.2.50
    udp:
      default: deny
      rules:
        - action: allow
          destination: 198.51.100.10
          ports:
            - 53
`

	assignments, err := Decode(
		strings.NewReader(document),
	)
	if err != nil {
		t.Fatal(err)
	}

	p := testAssignedPolicy(t, assignments)

	tests := []struct {
		destination string
		tcp         bool
		udp         bool
	}{
		{"192.0.2.10:443", true, false},
		{"192.0.2.10:8000", true, false},
		{"192.0.2.10:8050", true, false},
		{"192.0.2.10:8100", true, false},
		{"192.0.2.10:8101", false, false},
		{"192.0.2.10:80", false, false},
		{"192.0.2.50:443", false, false},
		{"198.51.100.10:53", false, true},
		{"198.51.100.10:443", false, false},
	}

	for _, tt := range tests {
		t.Run(tt.destination, func(t *testing.T) {
			destination := netip.MustParseAddrPort(
				tt.destination,
			)

			if got := p.AllowsTCP(destination); got != tt.tcp {
				t.Errorf(
					"TCP: got %v, want %v",
					got,
					tt.tcp,
				)
			}

			if got := p.AllowsUDP(destination); got != tt.udp {
				t.Errorf(
					"UDP: got %v, want %v",
					got,
					tt.udp,
				)
			}
		})
	}
}

func TestDecodeDefaultDeny(t *testing.T) {
	document := testConfigurationPrefix + `
    tcp: {}
    udp: {}
`

	assignments, err := Decode(
		strings.NewReader(document),
	)
	if err != nil {
		t.Fatal(err)
	}

	p := testAssignedPolicy(t, assignments)

	destination := netip.MustParseAddrPort(
		"192.0.2.10:443",
	)

	if p.AllowsTCP(destination) ||
		p.AllowsUDP(destination) {
		t.Fatal("implicit default-deny was not enforced")
	}
}

func TestDecodeInvalidConfiguration(t *testing.T) {
	tests := []struct {
		name     string
		document string
	}{
		{
			"empty document",
			"",
		},
		{
			"missing version",
			"policies: {}",
		},
		{
			"unsupported version",
			"version: 2",
		},
		{
			"unknown root field",
			"version: 1\nunknown: true",
		},
		{
			"removed standalone network field",
			"version: 1\nnetwork: {}",
		},
		{
			"unknown network field",
			testConfigurationPrefix + `
    unknown: true
`,
		},
		{
			"unknown protocol field",
			testConfigurationPrefix + `
    tcp:
      defaut: deny
`,
		},
		{
			"invalid default action",
			testConfigurationPrefix + `
    tcp:
      default: invalid
`,
		},
		{
			"duplicate field",
			"version: 1\nversion: 1",
		},
		{
			"multiple documents",
			"version: 1\n---\nversion: 1",
		},
		{
			"malformed YAML",
			"version: [",
		},
		{
			"invalid destination",
			testConfigurationPrefix + `
    tcp:
      rules:
        - action: allow
          destination: invalid
`,
		},
		{
			"invalid port",
			testConfigurationPrefix + `
    tcp:
      rules:
        - action: allow
          destination: 192.0.2.10
          ports: [65536]
`,
		},
		{
			"reversed port range",
			testConfigurationPrefix + `
    tcp:
      rules:
        - action: allow
          destination: 192.0.2.10
          ports: [8100-8000]
`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assignments, err := Decode(
				strings.NewReader(tt.document),
			)

			if err == nil {
				t.Fatal("invalid configuration accepted")
			}

			if assignments.Count() != 0 {
				t.Fatal("invalid configuration returned partial assignments")
			}
		})
	}
}

func TestLoadConfiguration(t *testing.T) {
	path := filepath.Join(
		t.TempDir(),
		"policy.yaml",
	)

	document := testConfigurationPrefix + `
    tcp:
      default: deny
    udp:
      default: deny
`

	if err := os.WriteFile(
		path,
		[]byte(document),
		0600,
	); err != nil {
		t.Fatal(err)
	}

	assignments, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	if assignments.Count() != 1 {
		t.Fatalf(
			"expected one VM assignment, got %d",
			assignments.Count(),
		)
	}

	p := testAssignedPolicy(t, assignments)

	destination := netip.MustParseAddrPort(
		"192.0.2.10:443",
	)

	if p.AllowsTCP(destination) ||
		p.AllowsUDP(destination) {
		t.Fatal("loaded configuration did not enforce default-deny")
	}
}

func TestLoadMissingConfiguration(t *testing.T) {
	path := filepath.Join(
		t.TempDir(),
		"missing.yaml",
	)

	if _, err := Load(path); err == nil {
		t.Fatal("missing configuration accepted")
	}
}
