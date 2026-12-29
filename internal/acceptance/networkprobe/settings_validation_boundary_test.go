package networkprobe

import (
	"net/netip"
	"testing"
)

func TestProbeSettingsValidationExternalBoundaries(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*ExternalProbeSettings)
		valid  bool
	}{
		{
			"zero DNS response code",
			func(settings *ExternalProbeSettings) {
				settings.DNSRCode = 0
			},
			true,
		},
		{
			"maximum DNS response code",
			func(settings *ExternalProbeSettings) {
				settings.DNSRCode = 15
			},
			true,
		},
		{
			"duplicate admitted TCP endpoints",
			func(settings *ExternalProbeSettings) {
				settings.TCPAllowed[1] = settings.TCPAllowed[0]
			},
			false,
		},
		{
			"conflicting TCP endpoint",
			func(settings *ExternalProbeSettings) {
				settings.TCPDenied = settings.TCPAllowed[0]
			},
			false,
		},
		{
			"conflicting UDP endpoint",
			func(settings *ExternalProbeSettings) {
				settings.UDPDenied = settings.UDPAllowed
			},
			false,
		},
		{
			"missing UDP echo",
			func(settings *ExternalProbeSettings) {
				settings.UDPEcho = netip.AddrPort{}
			},
			false,
		},
		{
			"invalid source",
			func(settings *ExternalProbeSettings) {
				settings.Source = netip.MustParseAddr("0.0.0.0")
			},
			false,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			settings := newExternalPhaseTestFixture(
				t,
				externalProbeInitial,
				false,
			).settings

			test.mutate(&settings)

			before := settings

			if settings.Valid() != test.valid {
				t.Fatalf("unexpected validation result: %+v", settings)
			}

			if settings != before {
				t.Fatal("external settings modified during validation")
			}
		})
	}
}

func TestProbeSettingsValidationLocalBoundaries(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*LocalConnectivitySettings)
	}{
		{
			"invalid source",
			func(settings *LocalConnectivitySettings) {
				settings.Source = netip.Addr{}
			},
		},
		{
			"invalid gateway",
			func(settings *LocalConnectivitySettings) {
				settings.Gateway = netip.Addr{}
			},
		},
		{
			"invalid expected address",
			func(settings *LocalConnectivitySettings) {
				settings.DNSAddress = netip.Addr{}
			},
		},
		{
			"missing gateway DNS name",
			func(settings *LocalConnectivitySettings) {
				settings.GatewayName = ""
			},
		},
		{
			"missing host DNS name",
			func(settings *LocalConnectivitySettings) {
				settings.DNSName = ""
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			settings := newLocalConnectivityTestFixture(t).settings

			test.mutate(&settings)

			before := settings

			if settings.Valid() {
				t.Fatalf("invalid local settings accepted: %+v", settings)
			}

			if settings != before {
				t.Fatal("local settings modified during validation")
			}
		})
	}
}
