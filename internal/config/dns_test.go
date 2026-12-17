package config

import (
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/policy"
)

func TestDNSResolverConfiguration(t *testing.T) {
	tests := []struct {
		name     string
		settings string
		want     policy.DNSResolver
	}{
		{
			name: "implicit disabled",
			want: policy.DNSResolverDisabled,
		},
		{
			name:     "explicit disabled",
			settings: "    dns:\n      resolver: disabled\n",
			want:     policy.DNSResolverDisabled,
		},
		{
			name:     "native host",
			settings: "    dns:\n      resolver: host\n",
			want:     policy.DNSResolverHost,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			document := testConfigurationPrefix +
				"    tcp:\n      default: deny\n" +
				"    udp:\n      default: deny\n" +
				tt.settings

			assignments, err := Decode(
				strings.NewReader(document),
			)
			if err != nil {
				t.Fatal(err)
			}

			p := testAssignedPolicy(t, assignments)

			if got := p.DNSResolver(); got != tt.want {
				t.Fatalf(
					"DNS resolver: got %q, want %q",
					got,
					tt.want,
				)
			}
		})
	}
}

func TestInvalidDNSResolver(t *testing.T) {
	const document = `
version: 1
policies:
  developer:
    dns:
      resolver: unsupported
`

	if _, err := Decode(
		strings.NewReader(document),
	); err == nil {
		t.Fatal("invalid DNS resolver accepted")
	}
}
