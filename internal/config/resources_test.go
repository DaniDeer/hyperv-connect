package config

import (
	"fmt"
	"strings"
	"testing"
)

func TestResourceSettingsDefaults(t *testing.T) {
	settings, err := (ResourceConfig{}).Compile()
	if err != nil {
		t.Fatal(err)
	}

	for _, s := range []ResourceSettings{
		{},
		settings,
		(CompiledConfig{}).Resources(),
	} {
		if s.TCPMaxActiveSessions() != 8 ||
			s.TCPMaxInFlight() != 32 ||
			s.UDPMaxActiveFlows() != 32 ||
			s.HTTPMaxConnections() != 16 ||
			s.DNSMaxTCPConnections() != 16 ||
			s.DNSMaxUDPRequests() != 32 ||
			s.DNSMaxConcurrentLookups() != 32 {
			t.Fatalf("unexpected resource defaults: %+v", s)
		}
	}
}

func TestResourceConfigurationLimits(t *testing.T) {
	tests := []struct {
		section string
		key     string
		maximum int
		read    func(ResourceSettings) int
	}{
		{"tcp", "maxActiveSessions", 128, ResourceSettings.TCPMaxActiveSessions},
		{"tcp", "maxInFlight", 256, ResourceSettings.TCPMaxInFlight},
		{"udp", "maxActiveFlows", 512, ResourceSettings.UDPMaxActiveFlows},
		{"http", "maxConnections", 128, ResourceSettings.HTTPMaxConnections},
		{"dns", "maxTCPConnections", 128, ResourceSettings.DNSMaxTCPConnections},
		{"dns", "maxUDPRequests", 256, ResourceSettings.DNSMaxUDPRequests},
		{"dns", "maxConcurrentLookups", 128, ResourceSettings.DNSMaxConcurrentLookups},
	}

	for _, tc := range tests {
		t.Run(tc.section+"/"+tc.key, func(t *testing.T) {
			for _, value := range []int{1, 2, tc.maximum} {
				source := fmt.Sprintf(
					"version: 1\nresources:\n  %s:\n    %s: %d\n",
					tc.section,
					tc.key,
					value,
				)

				compiled, err := DecodeCompiled(strings.NewReader(source))
				if err != nil {
					t.Fatal(err)
				}

				settings := compiled.Resources()

				if got := tc.read(settings); got != value {
					t.Fatalf("got %d, want %d", got, value)
				}

				for _, other := range tests {
					if other.section == tc.section && other.key == tc.key {
						continue
					}

					want := other.read(ResourceSettings{})

					if got := other.read(settings); got != want {
						t.Fatalf(
							"unrelated limit %s.%s changed: got %d, want %d",
							other.section,
							other.key,
							got,
							want,
						)
					}
				}
			}

			for _, value := range []int{0, -1, tc.maximum + 1} {
				source := fmt.Sprintf(
					"version: 1\nresources:\n  %s:\n    %s: %d\n",
					tc.section,
					tc.key,
					value,
				)

				_, err := DecodeCompiled(strings.NewReader(source))

				if err == nil {
					t.Fatalf("accepted invalid resource limit %d", value)
				}

				if !strings.Contains(err.Error(), tc.section+"."+tc.key) {
					t.Fatalf("unexpected validation error: %v", err)
				}
			}
		})
	}
}

func TestResourceConfigurationInvalidYAML(t *testing.T) {
	tests := []string{
		"resources: null\n",
		"resources: []\n",
		"resources:\n  unknown: {}\n",
		"resources:\n  tcp: null\n",
		"resources:\n  tcp:\n    unknown: 8\n",
		"resources:\n  tcp:\n    maxActiveSessions: null\n",
		"resources:\n  tcp:\n    maxActiveSessions: true\n",
		"resources:\n  tcp:\n    maxActiveSessions: 1.5\n",
		"resources:\n  tcp:\n    maxActiveSessions: \"8\"\n",
		"resources:\n  tcp:\n    maxActiveSessions: []\n",
		"resources:\n  tcp:\n    maxActiveSessions: 8\n    maxActiveSessions: 9\n",
	}

	for _, source := range tests {
		t.Run(source, func(t *testing.T) {
			_, err := DecodeCompiled(strings.NewReader("version: 1\n" + source))

			if err == nil {
				t.Fatal("accepted invalid resource configuration")
			}
		})
	}
}

func TestResourceConfigurationCompatibility(t *testing.T) {
	for _, source := range []string{
		"version: 1\n",
		"version: 1\nresources: {}\n",
		"version: 1\nresources:\n  tcp: {}\n  udp: {}\n  http: {}\n  dns: {}\n",
	} {
		compiled, err := DecodeCompiled(strings.NewReader(source))
		if err != nil {
			t.Fatal(err)
		}

		if compiled.Resources() != (ResourceSettings{}) {
			t.Fatal("omitted resources changed default settings")
		}
	}
}

func TestResourceConfigurationOwnership(t *testing.T) {
	value := ResourceLimit(16)

	input := ResourceConfig{
		TCP: TCPResourceConfig{
			MaxActiveSessions: &value,
		},
	}

	first, err := input.Compile()
	if err != nil {
		t.Fatal(err)
	}

	value = 24

	second, err := input.Compile()
	if err != nil {
		t.Fatal(err)
	}

	if first.TCPMaxActiveSessions() != 16 {
		t.Fatal("compiled settings retained mutable input")
	}

	if second.TCPMaxActiveSessions() != 24 {
		t.Fatal("independent compilation did not observe new input")
	}

	value = 0

	invalid, err := input.Compile()
	if err == nil {
		t.Fatal("accepted invalid resource limit")
	}

	if invalid != (ResourceSettings{}) {
		t.Fatal("invalid configuration returned partial settings")
	}
}
