package profile

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
)

func validGuestNetworkDeclaration() *declaredGuestNetwork {
	return &declaredGuestNetwork{
		Interface: "hvconnect0",
		Address:   "192.168.127.2/24",
		Gateway: &declaredGateway{
			Address: "192.168.127.1",
			Name:    "gateway.hyperv-connect.test",
		},
	}
}

func validGuestNetworkValue() GuestNetworkProfile {
	return GuestNetworkProfile{
		Interface: "hvconnect0",
		Address:   netip.MustParsePrefix("192.168.127.2/24"),
		Gateway: GuestGatewayProfile{
			Address: netip.MustParseAddr("192.168.127.1"),
			Name:    "gateway.hyperv-connect.test",
		},
	}
}

func TestValidateGuestNetworkValid(t *testing.T) {
	tests := []struct {
		name   string
		change func(*declaredGuestNetwork, *GuestNetworkProfile)
	}{
		{
			name: "standard_network",
		},
		{
			name: "maximum_interface_length",
			change: func(p *declaredGuestNetwork, want *GuestNetworkProfile) {
				p.Interface = "_hvconnect12345"
				want.Interface = "_hvconnect12345"
			},
		},
		{
			name: "interface_special_characters",
			change: func(p *declaredGuestNetwork, want *GuestNetworkProfile) {
				p.Interface = "hv.0-_"
				want.Interface = "hv.0-_"
			},
		},
		{
			name: "dns_root_dot",
			change: func(p *declaredGuestNetwork, want *GuestNetworkProfile) {
				p.Gateway.Name = "Gateway.HyperV-Connect.test."
				want.Gateway.Name = "Gateway.HyperV-Connect.test."
			},
		},
		{
			name: "maximum_dns_name_length",
			change: func(p *declaredGuestNetwork, want *GuestNetworkProfile) {
				name := strings.Join([]string{
					strings.Repeat("a", 63),
					strings.Repeat("b", 63),
					strings.Repeat("c", 63),
					strings.Repeat("d", 61),
				}, ".")

				p.Gateway.Name = declaredString(name)
				want.Gateway.Name = name
			},
		},
		{
			name: "different_valid_prefix",
			change: func(p *declaredGuestNetwork, want *GuestNetworkProfile) {
				p.Address = "192.168.127.2/31"
				p.Gateway.Address = "192.168.127.3"

				want.Address = netip.MustParsePrefix(
					"192.168.127.2/31",
				)

				want.Gateway.Address = netip.MustParseAddr(
					"192.168.127.3",
				)
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			declared := validGuestNetworkDeclaration()
			want := validGuestNetworkValue()

			if test.change != nil {
				test.change(declared, &want)
			}

			got, err := validateGuestNetwork(declared)
			if err != nil {
				t.Fatalf("validateGuestNetwork() failed: %v", err)
			}

			if got != want {
				t.Errorf(
					"validateGuestNetwork() = %+v, want %+v",
					got,
					want,
				)
			}
		})
	}
}

func TestValidateGuestNetworkMissing(t *testing.T) {
	tests := []struct {
		name     string
		declared *declaredGuestNetwork
	}{
		{"missing_network", nil},
		{
			"missing_gateway",
			&declaredGuestNetwork{
				Interface: "hvconnect0",
				Address:   "192.168.127.2/24",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := validateGuestNetwork(test.declared)

			if !errors.Is(err, errGuestFields) {
				t.Fatalf("unexpected validation error: %v", err)
			}

			if got != (GuestNetworkProfile{}) {
				t.Error("missing network returned partial configuration")
			}
		})
	}
}

func TestValidateGuestNetworkInvalid(t *testing.T) {
	tests := []struct {
		name   string
		change func(*declaredGuestNetwork)
	}{
		{
			"missing_interface",
			func(p *declaredGuestNetwork) { p.Interface = "" },
		},
		{
			"oversized_interface",
			func(p *declaredGuestNetwork) {
				p.Interface = declaredString(strings.Repeat("a", 16))
			},
		},
		{
			"leading_dot",
			func(p *declaredGuestNetwork) { p.Interface = ".hvconnect0" },
		},
		{
			"leading_hyphen",
			func(p *declaredGuestNetwork) { p.Interface = "-hvconnect0" },
		},
		{
			"interface_path_separator",
			func(p *declaredGuestNetwork) { p.Interface = "hv/connect0" },
		},
		{
			"non_ascii_interface",
			func(p *declaredGuestNetwork) { p.Interface = "hvé0" },
		},
		{
			"missing_guest_address",
			func(p *declaredGuestNetwork) { p.Address = "" },
		},
		{
			"missing_prefix",
			func(p *declaredGuestNetwork) { p.Address = "192.168.127.2" },
		},
		{
			"invalid_prefix_length",
			func(p *declaredGuestNetwork) { p.Address = "192.168.127.2/33" },
		},
		{
			"ipv6_prefix",
			func(p *declaredGuestNetwork) { p.Address = "2001:db8::1/64" },
		},
		{
			"mapped_ipv6_prefix",
			func(p *declaredGuestNetwork) { p.Address = "::ffff:192.0.2.1/128" },
		},
		{
			"noncanonical_ipv4",
			func(p *declaredGuestNetwork) { p.Address = "192.168.127.002/24" },
		},
		{
			"unspecified_guest",
			func(p *declaredGuestNetwork) { p.Address = "0.0.0.0/0" },
		},
		{
			"multicast_guest",
			func(p *declaredGuestNetwork) { p.Address = "224.0.0.1/24" },
		},
		{
			"missing_gateway_address",
			func(p *declaredGuestNetwork) { p.Gateway.Address = "" },
		},
		{
			"invalid_gateway_address",
			func(p *declaredGuestNetwork) { p.Gateway.Address = "invalid" },
		},
		{
			"ipv6_gateway",
			func(p *declaredGuestNetwork) { p.Gateway.Address = "2001:db8::1" },
		},
		{
			"unspecified_gateway",
			func(p *declaredGuestNetwork) { p.Gateway.Address = "0.0.0.0" },
		},
		{
			"multicast_gateway",
			func(p *declaredGuestNetwork) { p.Gateway.Address = "224.0.0.1" },
		},
		{
			"gateway_outside_prefix",
			func(p *declaredGuestNetwork) {
				p.Gateway.Address = "192.168.128.1"
			},
		},
		{
			"gateway_equals_guest",
			func(p *declaredGuestNetwork) {
				p.Gateway.Address = "192.168.127.2"
			},
		},
		{
			"missing_dns_name",
			func(p *declaredGuestNetwork) { p.Gateway.Name = "" },
		},
		{
			"root_dns_name",
			func(p *declaredGuestNetwork) { p.Gateway.Name = "." },
		},
		{
			"leading_dns_hyphen",
			func(p *declaredGuestNetwork) { p.Gateway.Name = "-gateway.test" },
		},
		{
			"trailing_dns_hyphen",
			func(p *declaredGuestNetwork) { p.Gateway.Name = "gateway-.test" },
		},
		{
			"empty_dns_label",
			func(p *declaredGuestNetwork) { p.Gateway.Name = "gateway..test" },
		},
		{
			"multiple_root_dots",
			func(p *declaredGuestNetwork) { p.Gateway.Name = "gateway.test.." },
		},
		{
			"dns_underscore",
			func(p *declaredGuestNetwork) { p.Gateway.Name = "gateway_test" },
		},
		{
			"dns_non_ascii",
			func(p *declaredGuestNetwork) { p.Gateway.Name = "gatéway.test" },
		},
		{
			"oversized_dns_label",
			func(p *declaredGuestNetwork) {
				p.Gateway.Name = declaredString(strings.Repeat("a", 64))
			},
		},
		{
			"oversized_dns_name",
			func(p *declaredGuestNetwork) {
				p.Gateway.Name = declaredString(
					strings.Join([]string{
						strings.Repeat("a", 63),
						strings.Repeat("b", 63),
						strings.Repeat("c", 63),
						strings.Repeat("d", 62),
					}, "."),
				)
			},
		},
		{
			"sensitive_invalid_dns_name",
			func(p *declaredGuestNetwork) {
				p.Gateway.Name = "nonpublic-invalid_name.test"
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			declared := validGuestNetworkDeclaration()
			test.change(declared)

			got, err := validateGuestNetwork(declared)

			if !errors.Is(err, errGuestNetwork) {
				t.Fatalf("unexpected validation error: %v", err)
			}

			if !errors.Is(err, ErrInvalidProfile) {
				t.Error("expected invalid profile classification")
			}

			if got != (GuestNetworkProfile{}) {
				t.Error("invalid network returned partial configuration")
			}

			if strings.Contains(err.Error(), "nonpublic-") {
				t.Error("network diagnostic exposed private information")
			}
		})
	}
}
