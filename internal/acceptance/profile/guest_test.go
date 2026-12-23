package profile

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
)

func validGuestProbesDeclaration() *declaredGuestProbes {
	return &declaredGuestProbes{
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
	}
}

func validGuestProbesValue() GuestProbesProfile {
	return GuestProbesProfile{
		DNS: GuestDNSProfile{
			FQDN:          "server.example.test",
			ExpectedIPv4:  netip.MustParseAddr("192.0.2.10"),
			ExpectedRCode: 3,
		},
		TCP: GuestTCPProfile{
			Allowed: [2]netip.AddrPort{
				netip.MustParseAddrPort("192.0.2.10:8080"),
				netip.MustParseAddrPort("192.0.2.20:9090"),
			},
			Denied: netip.MustParseAddrPort("192.0.2.53:53"),
		},
		UDP: GuestUDPProfile{
			Echo:    netip.MustParseAddrPort("192.168.127.1:9000"),
			Allowed: netip.MustParseAddrPort("192.0.2.54:53"),
			Denied:  netip.MustParseAddrPort("192.0.2.53:53"),
		},
	}
}

func TestValidateGuestProbesValid(t *testing.T) {
	tests := []struct {
		name   string
		change func(*declaredGuestProbes, *GuestProbesProfile)
	}{
		{
			name: "standard_probes",
		},
		{
			name: "zero_dns_response_code",
			change: func(p *declaredGuestProbes, want *GuestProbesProfile) {
				p.DNS.ExpectedRCode = declaredNumber(0)
				want.DNS.ExpectedRCode = 0
			},
		},
		{
			name: "maximum_dns_response_code",
			change: func(p *declaredGuestProbes, want *GuestProbesProfile) {
				p.DNS.ExpectedRCode = declaredNumber(15)
				want.DNS.ExpectedRCode = 15
			},
		},
		{
			name: "dns_root_dot",
			change: func(p *declaredGuestProbes, want *GuestProbesProfile) {
				p.DNS.FQDN = "Server.Example.test."
				want.DNS.FQDN = "Server.Example.test."
			},
		},
		{
			name: "preserve_tcp_endpoint_order",
			change: func(p *declaredGuestProbes, want *GuestProbesProfile) {
				p.TCP.Allowed[0], p.TCP.Allowed[1] =
					p.TCP.Allowed[1], p.TCP.Allowed[0]

				want.TCP.Allowed[0], want.TCP.Allowed[1] =
					want.TCP.Allowed[1], want.TCP.Allowed[0]
			},
		},
		{
			name: "endpoint_port_boundaries",
			change: func(p *declaredGuestProbes, want *GuestProbesProfile) {
				p.TCP.Allowed[0] = "192.0.2.10:1"
				p.TCP.Allowed[1] = "192.0.2.20:65535"

				want.TCP.Allowed[0] = netip.MustParseAddrPort(
					"192.0.2.10:1",
				)

				want.TCP.Allowed[1] = netip.MustParseAddrPort(
					"192.0.2.20:65535",
				)
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			declared := validGuestProbesDeclaration()
			want := validGuestProbesValue()

			if test.change != nil {
				test.change(declared, &want)
			}

			got, err := validateGuestProbes(declared)
			if err != nil {
				t.Fatalf("validateGuestProbes() failed: %v", err)
			}

			if got != want {
				t.Error("validated guest probes did not match expected value")
			}
		})
	}
}

func TestValidateGuestProbesMissing(t *testing.T) {
	tests := []struct {
		name     string
		declared *declaredGuestProbes
	}{
		{"missing_probes", nil},
		{
			"missing_dns",
			&declaredGuestProbes{
				TCP: &declaredTCP{},
				UDP: &declaredUDP{},
			},
		},
		{
			"missing_tcp",
			&declaredGuestProbes{
				DNS: &declaredDNS{},
				UDP: &declaredUDP{},
			},
		},
		{
			"missing_udp",
			&declaredGuestProbes{
				DNS: &declaredDNS{},
				TCP: &declaredTCP{},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := validateGuestProbes(test.declared)

			if !errors.Is(err, errGuestFields) {
				t.Fatalf("unexpected validation error: %v", err)
			}

			if got != (GuestProbesProfile{}) {
				t.Error("missing probes returned partial configuration")
			}
		})
	}
}

func TestValidateGuestProbesInvalid(t *testing.T) {
	tests := []struct {
		name   string
		change func(*declaredGuestProbes)
		want   error
	}{
		{
			"missing_dns_name",
			func(p *declaredGuestProbes) { p.DNS.FQDN = "" },
			errGuestDNS,
		},
		{
			"invalid_dns_name",
			func(p *declaredGuestProbes) { p.DNS.FQDN = "-server.test" },
			errGuestDNS,
		},
		{
			"missing_expected_ipv4",
			func(p *declaredGuestProbes) { p.DNS.ExpectedIPv4 = "" },
			errGuestDNS,
		},
		{
			"invalid_expected_ipv4",
			func(p *declaredGuestProbes) { p.DNS.ExpectedIPv4 = "invalid" },
			errGuestDNS,
		},
		{
			"expected_ipv6",
			func(p *declaredGuestProbes) { p.DNS.ExpectedIPv4 = "2001:db8::1" },
			errGuestDNS,
		},
		{
			"unspecified_expected_address",
			func(p *declaredGuestProbes) { p.DNS.ExpectedIPv4 = "0.0.0.0" },
			errGuestDNS,
		},
		{
			"multicast_expected_address",
			func(p *declaredGuestProbes) { p.DNS.ExpectedIPv4 = "224.0.0.1" },
			errGuestDNS,
		},
		{
			"missing_dns_response_code",
			func(p *declaredGuestProbes) { p.DNS.ExpectedRCode = nil },
			errGuestDNS,
		},
		{
			"negative_dns_response_code",
			func(p *declaredGuestProbes) { p.DNS.ExpectedRCode = declaredNumber(-1) },
			errGuestDNS,
		},
		{
			"oversized_dns_response_code",
			func(p *declaredGuestProbes) { p.DNS.ExpectedRCode = declaredNumber(16) },
			errGuestDNS,
		},
		{
			"missing_tcp_allowed",
			func(p *declaredGuestProbes) { p.TCP.Allowed = nil },
			errGuestTCP,
		},
		{
			"one_tcp_endpoint",
			func(p *declaredGuestProbes) { p.TCP.Allowed = p.TCP.Allowed[:1] },
			errGuestTCP,
		},
		{
			"three_tcp_endpoints",
			func(p *declaredGuestProbes) {
				p.TCP.Allowed = append(p.TCP.Allowed, "192.0.2.30:80")
			},
			errGuestTCP,
		},
		{
			"invalid_first_tcp_endpoint",
			func(p *declaredGuestProbes) { p.TCP.Allowed[0] = "invalid" },
			errGuestTCP,
		},
		{
			"invalid_second_tcp_endpoint",
			func(p *declaredGuestProbes) { p.TCP.Allowed[1] = "192.0.2.20" },
			errGuestTCP,
		},
		{
			"ipv6_tcp_endpoint",
			func(p *declaredGuestProbes) { p.TCP.Allowed[0] = "[2001:db8::1]:80" },
			errGuestTCP,
		},
		{
			"mapped_ipv6_tcp_endpoint",
			func(p *declaredGuestProbes) {
				p.TCP.Allowed[0] = "[::ffff:192.0.2.10]:80"
			},
			errGuestTCP,
		},
		{
			"zero_tcp_port",
			func(p *declaredGuestProbes) { p.TCP.Allowed[0] = "192.0.2.10:0" },
			errGuestTCP,
		},
		{
			"oversized_tcp_port",
			func(p *declaredGuestProbes) { p.TCP.Allowed[0] = "192.0.2.10:65536" },
			errGuestTCP,
		},
		{
			"duplicate_allowed_tcp",
			func(p *declaredGuestProbes) { p.TCP.Allowed[1] = p.TCP.Allowed[0] },
			errGuestTCP,
		},
		{
			"missing_denied_tcp",
			func(p *declaredGuestProbes) { p.TCP.Denied = "" },
			errGuestTCP,
		},
		{
			"denied_equals_first_allowed_tcp",
			func(p *declaredGuestProbes) { p.TCP.Denied = p.TCP.Allowed[0] },
			errGuestTCP,
		},
		{
			"denied_equals_second_allowed_tcp",
			func(p *declaredGuestProbes) { p.TCP.Denied = p.TCP.Allowed[1] },
			errGuestTCP,
		},
		{
			"missing_udp_echo",
			func(p *declaredGuestProbes) { p.UDP.Echo = "" },
			errGuestUDP,
		},
		{
			"missing_udp_allowed",
			func(p *declaredGuestProbes) { p.UDP.Allowed = "" },
			errGuestUDP,
		},
		{
			"missing_udp_denied",
			func(p *declaredGuestProbes) { p.UDP.Denied = "" },
			errGuestUDP,
		},
		{
			"zero_udp_port",
			func(p *declaredGuestProbes) { p.UDP.Echo = "192.168.127.1:0" },
			errGuestUDP,
		},
		{
			"denied_equals_allowed_udp",
			func(p *declaredGuestProbes) { p.UDP.Denied = p.UDP.Allowed },
			errGuestUDP,
		},
		{
			"sensitive_invalid_endpoint",
			func(p *declaredGuestProbes) {
				p.TCP.Allowed[0] = "nonpublic-invalid-endpoint"
			},
			errGuestTCP,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			declared := validGuestProbesDeclaration()
			test.change(declared)

			got, err := validateGuestProbes(declared)

			if !errors.Is(err, test.want) {
				t.Fatalf("unexpected validation error: %v", err)
			}

			if !errors.Is(err, ErrInvalidProfile) {
				t.Error("expected invalid profile classification")
			}

			if got != (GuestProbesProfile{}) {
				t.Error("invalid probes returned partial settings")
			}

			if strings.Contains(err.Error(), "nonpublic-") {
				t.Error("probe diagnostic exposed private information")
			}
		})
	}
}

func validGuestDeclaration() *declaredGuest {
	return &declaredGuest{
		ReportDirectory: "./guest-acceptance",
		Network:         validGuestNetworkDeclaration(),
		Probes:          validGuestProbesDeclaration(),
	}
}

func validGuestValue() GuestProfile {
	return GuestProfile{
		ReportDirectory: "./guest-acceptance",
		Network:         validGuestNetworkValue(),
		Probes:          validGuestProbesValue(),
	}
}

func TestValidateGuestProfileValid(t *testing.T) {
	got, err := validateGuestProfile(validGuestDeclaration())
	if err != nil {
		t.Fatalf("validateGuestProfile() failed: %v", err)
	}

	if got != validGuestValue() {
		t.Error("validated guest profile did not match expected value")
	}
}

func TestValidateGuestProfileOwnership(t *testing.T) {
	declared := validGuestDeclaration()

	got, err := validateGuestProfile(declared)
	if err != nil {
		t.Fatalf("validateGuestProfile() failed: %v", err)
	}

	declared.ReportDirectory = "changed"
	declared.Network.Interface = "changed"
	declared.Network.Gateway.Name = "changed.test"
	declared.Probes.TCP.Allowed[0] = "192.0.2.100:80"
	*declared.Probes.DNS.ExpectedRCode = 15

	if got != validGuestValue() {
		t.Error("validated guest profile retained mutable declared state")
	}
}

func TestValidateGuestProfileInvalid(t *testing.T) {
	check := func(
		t *testing.T,
		declared *declaredGuest,
		want error,
	) {
		t.Helper()

		got, err := validateGuestProfile(declared)

		if !errors.Is(err, want) {
			t.Fatalf("unexpected validation error: %v", err)
		}

		if !errors.Is(err, ErrInvalidProfile) {
			t.Error("expected invalid profile classification")
		}

		if got != (GuestProfile{}) {
			t.Error("invalid guest profile returned partial settings")
		}
	}

	t.Run("missing_guest", func(t *testing.T) {
		check(t, nil, errGuestFields)
	})

	tests := []struct {
		name   string
		change func(*declaredGuest)
		want   error
	}{
		{
			"missing_report_directory",
			func(p *declaredGuest) { p.ReportDirectory = "" },
			errProfileDirectory,
		},
		{
			"blank_report_directory",
			func(p *declaredGuest) { p.ReportDirectory = " " },
			errProfileDirectory,
		},
		{
			"control_character_directory",
			func(p *declaredGuest) { p.ReportDirectory = "report\npath" },
			errProfileDirectory,
		},
		{
			"missing_network",
			func(p *declaredGuest) { p.Network = nil },
			errGuestFields,
		},
		{
			"invalid_network",
			func(p *declaredGuest) { p.Network.Address = "invalid" },
			errGuestNetwork,
		},
		{
			"missing_probes",
			func(p *declaredGuest) { p.Probes = nil },
			errGuestFields,
		},
		{
			"invalid_probes",
			func(p *declaredGuest) { p.Probes.TCP.Allowed = nil },
			errGuestTCP,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			declared := validGuestDeclaration()
			test.change(declared)
			check(t, declared, test.want)
		})
	}
}
