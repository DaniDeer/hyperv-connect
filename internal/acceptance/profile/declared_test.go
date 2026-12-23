package profile

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

const declaredHostYAML = `
schemaVersion: 1
role: host
mode: standard
host:
  artifactDirectory: "./artifacts"
  expectedRevision: "0123456789abcdef0123456789abcdef01234567"
  productionConfig: config.local.yaml
  evidence:
    consoleLog: host-acceptance.log
    fileLog: host-managed.jsonl
`

const declaredGuestYAML = `
schemaVersion: 1
role: guest
mode: capacity
guest:
  reportDirectory: "./guest-acceptance"
  network:
    interface: hvconnect0
    address: "192.168.127.2/24"
    gateway:
      address: "192.168.127.1"
      name: gateway.hyperv-connect.test
  probes:
    dns:
      fqdn: server.example.test
      expectedIPv4: "192.0.2.10"
      expectedRCode: 3
    tcp:
      allowed:
        - "192.0.2.10:8080"
        - "192.0.2.20:9090"
      denied: "192.0.2.53:53"
    udp:
      echo: "192.168.127.1:9000"
      allowed: "192.0.2.54:53"
      denied: "192.0.2.53:53"
`

const declaredVerifyYAML = `
schemaVersion: 1
role: verify
mode: standard
verify:
  artifactDirectory: "./artifacts"
  hostEvidenceDirectory: "./host-evidence"
  guestEvidenceDirectory: "./guest-evidence"
  expectedRevision: "0123456789abcdef0123456789abcdef01234567"
`

func declaredNumber(value int64) *declaredInteger {
	number := declaredInteger(value)
	return &number
}

func TestDecodeDeclaredProfileValid(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  declaredProfile
	}{
		{
			name:  "host_profile",
			input: declaredHostYAML,
			want: declaredProfile{
				SchemaVersion: declaredNumber(1),
				Role:          "host",
				Mode:          "standard",
				Host: &declaredHost{
					ArtifactDirectory: "./artifacts",
					ExpectedRevision:  "0123456789abcdef0123456789abcdef01234567",
					ProductionConfig:  "config.local.yaml",
					Evidence: &declaredHostEvidence{
						ConsoleLog: "host-acceptance.log",
						FileLog:    "host-managed.jsonl",
					},
				},
			},
		},
		{
			name:  "guest_profile",
			input: declaredGuestYAML,
			want: declaredProfile{
				SchemaVersion: declaredNumber(1),
				Role:          "guest",
				Mode:          "capacity",
				Guest: &declaredGuest{
					ReportDirectory: "./guest-acceptance",
					Network: &declaredGuestNetwork{
						Interface: "hvconnect0",
						Address:   "192.168.127.2/24",
						Gateway: &declaredGateway{
							Address: "192.168.127.1",
							Name:    "gateway.hyperv-connect.test",
						},
					},
					Probes: &declaredGuestProbes{
						DNS: &declaredDNS{
							FQDN:          "server.example.test",
							ExpectedIPv4:  "192.0.2.10",
							ExpectedRCode: declaredNumber(3),
						},
						TCP: &declaredTCP{
							Allowed: []declaredString{
								"192.0.2.10:8080",
								"192.0.2.20:9090",
							},
							Denied: "192.0.2.53:53",
						},
						UDP: &declaredUDP{
							Echo:    "192.168.127.1:9000",
							Allowed: "192.0.2.54:53",
							Denied:  "192.0.2.53:53",
						},
					},
				},
			},
		},
		{
			name:  "verify_profile",
			input: declaredVerifyYAML,
			want: declaredProfile{
				SchemaVersion: declaredNumber(1),
				Role:          "verify",
				Mode:          "standard",
				Verify: &declaredVerify{
					ArtifactDirectory:      "./artifacts",
					HostEvidenceDirectory:  "./host-evidence",
					GuestEvidenceDirectory: "./guest-evidence",
					ExpectedRevision:       "0123456789abcdef0123456789abcdef01234567",
				},
			},
		},
		{
			name:  "empty_mapping",
			input: "{}",
			want:  declaredProfile{},
		},
		{
			name:  "omitted_dns_response_code",
			input: "guest: {probes: {dns: {}}}",
			want: declaredProfile{
				Guest: &declaredGuest{
					Probes: &declaredGuestProbes{
						DNS: &declaredDNS{},
					},
				},
			},
		},
		{
			name:  "explicit_zero_dns_response_code",
			input: "guest: {probes: {dns: {expectedRCode: 0}}}",
			want: declaredProfile{
				Guest: &declaredGuest{
					Probes: &declaredGuestProbes{
						DNS: &declaredDNS{
							ExpectedRCode: declaredNumber(0),
						},
					},
				},
			},
		},
		{
			name:  "semantic_role_validation_deferred",
			input: "role: future\n",
			want: declaredProfile{
				Role: "future",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := decodeDeclaredProfile([]byte(test.input))

			if err != nil {
				t.Fatalf("decodeDeclaredProfile() failed: %v", err)
			}

			if !reflect.DeepEqual(got, test.want) {
				t.Error("decoded profile does not match expected declaration")
			}
		})
	}
}

func TestDecodeDeclaredProfileInvalidFields(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"unknown_root_field", "unknown: value"},
		{"unknown_host_field", "host: {unknown: value}"},
		{"unknown_host_evidence_field", "host: {evidence: {unknown: value}}"},
		{"unknown_guest_field", "guest: {unknown: value}"},
		{"unknown_guest_network_field", "guest: {network: {unknown: value}}"},
		{"unknown_gateway_field", "guest: {network: {gateway: {unknown: value}}}"},
		{"unknown_dns_field", "guest: {probes: {dns: {unknown: value}}}"},
		{"unknown_tcp_field", "guest: {probes: {tcp: {unknown: value}}}"},
		{"unknown_udp_field", "guest: {probes: {udp: {unknown: value}}}"},
		{"unknown_verify_field", "verify: {unknown: value}"},
		{"quoted_schema_version", `schemaVersion: "1"`},
		{"integer_role", "role: 1"},
		{"integer_mode", "mode: 1"},
		{"integer_path", "host: {artifactDirectory: 123}"},
		{"quoted_dns_response_code", `guest: {probes: {dns: {expectedRCode: "3"}}}`},
		{"integer_tcp_endpoint", "guest: {probes: {tcp: {allowed: [123]}}}"},
		{"scalar_host_section", "host: example"},
		{"sequence_guest_section", "guest: [example]"},
		{"scalar_tcp_allowed", "guest: {probes: {tcp: {allowed: example}}}"},
		{"invalid_explicit_integer", "schemaVersion: !!int not-an-integer"},
		{
			"sensitive_unknown_field",
			"role: guest\nnonpublic-key: nonpublic-value\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := decodeDeclaredProfile([]byte(test.input))

			if !errors.Is(err, errProfileFields) {
				t.Fatalf("unexpected error: %v", err)
			}

			if !errors.Is(err, ErrInvalidProfile) {
				t.Error("expected invalid profile classification")
			}

			if !reflect.DeepEqual(got, declaredProfile{}) {
				t.Error("invalid input returned a partial declaration")
			}

			if strings.Contains(err.Error(), "nonpublic-") {
				t.Error("profile diagnostic exposed private information")
			}
		})
	}
}

func TestDecodeDeclaredProfileInvalidStructure(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"empty_input", ""},
		{"null_field", "role: null"},
		{"duplicate_field", "role: host\nrole: guest"},
		{"multiple_documents", "role: host\n---\nrole: guest"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := decodeDeclaredProfile([]byte(test.input))

			if !errors.Is(err, errProfileYAML) {
				t.Fatalf("unexpected structure error: %v", err)
			}

			if !reflect.DeepEqual(got, declaredProfile{}) {
				t.Error("invalid structure returned a partial declaration")
			}
		})
	}
}
