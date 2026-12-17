package config

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/Microsoft/go-winio/pkg/guid"
)

const assignmentConfiguration = `
version: 1

connections:
  virtualMachines:
    - id: "11111111-1111-1111-1111-111111111111"
      policy: developer

    - id: "22222222-2222-2222-2222-222222222222"
      policy: restricted

    - id: "33333333-3333-3333-3333-333333333333"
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

func TestCompileAssignments(t *testing.T) {
	assignments, err := Decode(
		strings.NewReader(assignmentConfiguration),
	)
	if err != nil {
		t.Fatal(err)
	}

	if assignments.Count() != 3 {
		t.Fatalf(
			"expected 3 assignments, got %d",
			assignments.Count(),
		)
	}

	tests := []struct {
		id          string
		destination string
		authorized  bool
		allowed     bool
	}{
		{
			"11111111-1111-1111-1111-111111111111",
			"198.51.100.10:443",
			true,
			true,
		},
		{
			"22222222-2222-2222-2222-222222222222",
			"192.0.2.10:443",
			true,
			true,
		},
		{
			"22222222-2222-2222-2222-222222222222",
			"192.0.2.10:80",
			true,
			false,
		},
		{
			"33333333-3333-3333-3333-333333333333",
			"192.0.2.20:443",
			true,
			true,
		},
		{
			"44444444-4444-4444-4444-444444444444",
			"192.0.2.10:443",
			false,
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.id+"/"+tt.destination, func(t *testing.T) {
			id, err := guid.FromString(tt.id)
			if err != nil {
				t.Fatal(err)
			}

			p, authorized := assignments.PolicyForVM(id)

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

func TestEmptyAssignments(t *testing.T) {
	assignments, err := Decode(
		strings.NewReader("version: 1\n"),
	)
	if err != nil {
		t.Fatal(err)
	}

	if assignments.Count() != 0 {
		t.Fatal("unexpected VM assignments")
	}

	id, err := guid.FromString(
		"11111111-1111-1111-1111-111111111111",
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, authorized := assignments.PolicyForVM(id); authorized {
		t.Fatal("unconfigured virtual machine authorized")
	}
}

func TestInvalidAssignments(t *testing.T) {
	tests := []struct {
		name string
		old  string
		new  string
	}{
		{
			"invalid VM ID",
			"11111111-1111-1111-1111-111111111111",
			"invalid",
		},
		{
			"zero VM ID",
			"11111111-1111-1111-1111-111111111111",
			"00000000-0000-0000-0000-000000000000",
		},
		{
			"duplicate VM ID",
			"22222222-2222-2222-2222-222222222222",
			"11111111-1111-1111-1111-111111111111",
		},
		{
			"unknown policy",
			"policy: developer",
			"policy: unknown",
		},
		{
			"missing policy",
			"policy: developer",
			`policy: ""`,
		},
		{
			"invalid network profile",
			"default: allow",
			"default: invalid",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			document := strings.Replace(
				assignmentConfiguration,
				tt.old,
				tt.new,
				1,
			)

			if _, err := Decode(
				strings.NewReader(document),
			); err == nil {
				t.Fatal("invalid configuration accepted")
			}
		})
	}
}
