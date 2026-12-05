package policy

import (
	"net/netip"
	"testing"
)

func TestNetworkRulesDefaultActions(t *testing.T) {
	destination := netip.MustParseAddrPort("192.0.2.10:443")

	tests := []struct {
		name       string
		tcpDefault Action
		udpDefault Action
		wantTCP    bool
		wantUDP    bool
	}{
		{"implicit deny", "", "", false, false},
		{"explicit deny", Deny, Deny, false, false},
		{"explicit allow", Allow, Allow, true, true},
		{"TCP only", Allow, Deny, true, false},
		{"UDP only", Deny, Allow, false, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := NewFromRules(NetworkRules{
				TCP: ProtocolRules{Default: tt.tcpDefault},
				UDP: ProtocolRules{Default: tt.udpDefault},
			})
			if err != nil {
				t.Fatal(err)
			}

			if got := p.AllowsTCP(destination); got != tt.wantTCP {
				t.Errorf("TCP: got %v, want %v", got, tt.wantTCP)
			}

			if got := p.AllowsUDP(destination); got != tt.wantUDP {
				t.Errorf("UDP: got %v, want %v", got, tt.wantUDP)
			}
		})
	}
}

func TestNetworkRulesCIDRAndPorts(t *testing.T) {
	p, err := NewFromRules(NetworkRules{
		TCP: ProtocolRules{
			Default: Deny,
			Rules: []Rule{
				{
					Action:      Allow,
					Destination: netip.MustParsePrefix("192.0.2.0/24"),
					Ports: []PortRange{
						{From: 443, To: 443},
						{From: 8000, To: 8100},
					},
				},
				{
					Action:      Allow,
					Destination: netip.MustParsePrefix("198.51.100.10/32"),
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		destination string
		want        bool
	}{
		{"192.0.2.10:443", true},
		{"192.0.2.20:443", true},
		{"192.0.2.10:8000", true},
		{"192.0.2.10:8050", true},
		{"192.0.2.10:8100", true},
		{"192.0.2.10:7999", false},
		{"192.0.2.10:8101", false},
		{"192.0.2.10:80", false},
		{"192.0.3.10:443", false},
		{"198.51.100.10:1", true},
		{"198.51.100.10:65535", true},
		{"198.51.100.11:443", false},
	}

	for _, tt := range tests {
		t.Run(tt.destination, func(t *testing.T) {
			destination := netip.MustParseAddrPort(tt.destination)

			if got := p.AllowsTCP(destination); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}

			if p.AllowsUDP(destination) {
				t.Fatal("TCP rule incorrectly authorized UDP")
			}
		})
	}
}

func TestNetworkRulesDenyPrecedence(t *testing.T) {
	allow := Rule{
		Action:      Allow,
		Destination: netip.MustParsePrefix("192.0.2.0/24"),
	}

	deny := Rule{
		Action:      Deny,
		Destination: netip.MustParsePrefix("192.0.2.10/32"),
		Ports:       []PortRange{{From: 443, To: 443}},
	}

	tests := []struct {
		name  string
		rules []Rule
	}{
		{"allow before deny", []Rule{allow, deny}},
		{"deny before allow", []Rule{deny, allow}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := NewFromRules(NetworkRules{
				TCP: ProtocolRules{
					Default: Allow,
					Rules:   tt.rules,
				},
			})
			if err != nil {
				t.Fatal(err)
			}

			if p.AllowsTCP(netip.MustParseAddrPort("192.0.2.10:443")) {
				t.Fatal("explicit deny did not take precedence")
			}

			if !p.AllowsTCP(netip.MustParseAddrPort("192.0.2.10:80")) {
				t.Fatal("unrelated port denied")
			}

			if !p.AllowsTCP(netip.MustParseAddrPort("192.0.2.20:443")) {
				t.Fatal("unrelated address denied")
			}
		})
	}
}

func TestNetworkRulesInvalidDestinations(t *testing.T) {
	p, err := NewFromRules(NetworkRules{
		TCP: ProtocolRules{Default: Allow},
		UDP: ProtocolRules{Default: Allow},
	})
	if err != nil {
		t.Fatal(err)
	}

	destinations := []string{
		"0.0.0.0:443",
		"127.0.0.1:443",
		"169.254.169.254:443",
		"224.0.0.1:443",
		"255.255.255.255:443",
		"192.0.2.10:0",
		"[::1]:443",
		"[2001:db8::1]:443",
	}

	for _, value := range destinations {
		t.Run(value, func(t *testing.T) {
			destination := netip.MustParseAddrPort(value)

			if p.AllowsTCP(destination) || p.AllowsUDP(destination) {
				t.Fatal("unsupported destination allowed")
			}
		})
	}

	if p.AllowsTCP(netip.AddrPort{}) || p.AllowsUDP(netip.AddrPort{}) {
		t.Fatal("invalid address allowed")
	}
}

func TestNetworkRulesValidation(t *testing.T) {
	tests := []struct {
		name  string
		rules ProtocolRules
	}{
		{
			name:  "invalid default",
			rules: ProtocolRules{Default: Action("invalid")},
		},
		{
			name: "invalid action",
			rules: ProtocolRules{
				Rules: []Rule{
					{
						Action:      Action("invalid"),
						Destination: netip.MustParsePrefix("192.0.2.0/24"),
					},
				},
			},
		},
		{
			name: "invalid prefix",
			rules: ProtocolRules{
				Rules: []Rule{{Action: Allow}},
			},
		},
		{
			name: "IPv6 prefix",
			rules: ProtocolRules{
				Rules: []Rule{
					{
						Action:      Allow,
						Destination: netip.MustParsePrefix("2001:db8::/32"),
					},
				},
			},
		},
		{
			name: "prefix with host bits",
			rules: ProtocolRules{
				Rules: []Rule{
					{
						Action:      Allow,
						Destination: netip.MustParsePrefix("192.0.2.10/24"),
					},
				},
			},
		},
		{
			name: "zero port",
			rules: ProtocolRules{
				Rules: []Rule{
					{
						Action:      Allow,
						Destination: netip.MustParsePrefix("192.0.2.0/24"),
						Ports:       []PortRange{{From: 0, To: 443}},
					},
				},
			},
		},
		{
			name: "reversed port range",
			rules: ProtocolRules{
				Rules: []Rule{
					{
						Action:      Allow,
						Destination: netip.MustParsePrefix("192.0.2.0/24"),
						Ports:       []PortRange{{From: 8100, To: 8000}},
					},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := NewFromRules(NetworkRules{
				TCP: ProtocolRules{Default: Allow},
				UDP: tt.rules,
			})

			if err == nil {
				t.Fatal("invalid configuration accepted")
			}

			if p != (Policy{}) {
				t.Fatal("invalid configuration did not return zero policy")
			}
		})
	}
}

func TestNetworkRulesConfigurationIsolation(t *testing.T) {
	rules := NetworkRules{
		TCP: ProtocolRules{
			Default: Deny,
			Rules: []Rule{
				{
					Action:      Allow,
					Destination: netip.MustParsePrefix("192.0.2.0/24"),
					Ports:       []PortRange{{From: 443, To: 443}},
				},
			},
		},
	}

	p, err := NewFromRules(rules)
	if err != nil {
		t.Fatal(err)
	}

	rules.TCP.Default = Allow
	rules.TCP.Rules[0].Action = Deny
	rules.TCP.Rules[0].Ports[0].From = 80
	rules.TCP.Rules[0].Ports[0].To = 80

	if !p.AllowsTCP(netip.MustParseAddrPort("192.0.2.10:443")) {
		t.Fatal("original authorization changed")
	}

	if p.AllowsTCP(netip.MustParseAddrPort("192.0.2.10:80")) {
		t.Fatal("modified port became authorized")
	}

	if p.AllowsTCP(netip.MustParseAddrPort("198.51.100.10:443")) {
		t.Fatal("modified default action affected policy")
	}
}

func TestNetworkRulesMultipleDestinations(t *testing.T) {
	p, err := NewFromRules(NetworkRules{
		TCP: ProtocolRules{
			Default: Deny,
			Rules: []Rule{
				{
					Action:      Allow,
					Destination: netip.MustParsePrefix("192.0.2.10/32"),
					Ports: []PortRange{
						{From: 443, To: 443},
					},
				},
				{
					Action:      Allow,
					Destination: netip.MustParsePrefix("198.51.100.20/32"),
					Ports: []PortRange{
						{From: 8080, To: 8080},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		destination string
		allowed     bool
	}{
		{"192.0.2.10:443", true},
		{"198.51.100.20:8080", true},
		{"192.0.2.10:8080", false},
		{"198.51.100.20:443", false},
		{"203.0.113.30:443", false},
	}

	for _, tt := range tests {
		t.Run(tt.destination, func(t *testing.T) {
			destination := netip.MustParseAddrPort(
				tt.destination,
			)

			if got := p.AllowsTCP(destination); got != tt.allowed {
				t.Errorf(
					"TCP authorization: got %v, want %v",
					got,
					tt.allowed,
				)
			}
		})
	}
}
