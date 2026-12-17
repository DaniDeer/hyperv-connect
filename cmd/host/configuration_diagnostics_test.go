package main

import (
	"net/netip"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/config"

	"github.com/Microsoft/go-winio/pkg/guid"
)

func TestRuntimeDiagnosticsConfiguration(t *testing.T) {
	document := testutil.HostConfiguration + `
telemetry:
  metrics:
    output: local
    interval: 5s
    onShutdown: true
`

	path := writeTestHostConfiguration(t, document)

	cfg, err := loadHostConfiguration(path, "", "")
	if err != nil {
		t.Fatal(err)
	}

	settings := cfg.Telemetry()

	if settings.Output() != config.MetricOutputLocal ||
		settings.Interval() != 5*time.Second ||
		!settings.OnShutdown() {
		t.Fatal("telemetry configuration was not preserved")
	}

	if cfg.Count() != 2 {
		t.Fatal("telemetry changed VM assignments")
	}

	id, err := guid.FromString(
		"22222222-2222-2222-2222-222222222222",
	)
	if err != nil {
		t.Fatal(err)
	}

	p, authorized := cfg.PolicyForVM(id)

	if !authorized {
		t.Fatal("configured VM was not authorized")
	}

	allowed := netip.MustParseAddrPort("192.0.2.10:443")
	denied := netip.MustParseAddrPort("192.0.2.10:80")

	if !p.AllowsTCP(allowed) ||
		p.AllowsTCP(denied) ||
		p.AllowsUDP(allowed) {
		t.Fatal("telemetry changed network policy")
	}

	unknown, err := guid.FromString(
		"33333333-3333-3333-3333-333333333333",
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, authorized := cfg.PolicyForVM(unknown); authorized {
		t.Fatal("telemetry authorized an unknown VM")
	}
}

func TestRuntimeDiagnosticsDefaults(t *testing.T) {
	path := writeTestHostConfiguration(
		t,
		testutil.HostConfiguration,
	)

	declarative, err := loadHostConfiguration(
		path, "", "",
	)
	if err != nil {
		t.Fatal(err)
	}

	legacy, err := loadHostConfiguration(
		"",
		"11111111-1111-1111-1111-111111111111",
		"192.0.2.10:443",
	)
	if err != nil {
		t.Fatal(err)
	}

	for _, cfg := range []hostConfiguration{
		declarative,
		legacy,
	} {
		settings := cfg.Telemetry()

		if settings.Output() != config.MetricOutputNone ||
			settings.Interval() != 0 ||
			settings.OnShutdown() {
			t.Fatal("diagnostics must be disabled by default")
		}
	}
}
