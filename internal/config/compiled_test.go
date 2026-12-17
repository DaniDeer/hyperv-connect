package config

import (
	"strings"
	"testing"
	"time"
)

const minimalCompiledConfig = `version: 1
connections:
  virtualMachines: []
policies: {}
`

func TestCompiledConfigurationTelemetry(t *testing.T) {
	tests := []struct {
		name      string
		yaml      string
		output    MetricOutput
		interval  time.Duration
		final     bool
		wantError bool
	}{
		{
			name:   "omitted telemetry",
			output: MetricOutputNone,
		},
		{
			name:   "empty telemetry",
			yaml:   "telemetry: {}\n",
			output: MetricOutputNone,
		},
		{
			name: "explicit disabled",
			yaml: `telemetry:
  metrics:
    output: none
`,
			output: MetricOutputNone,
		},
		{
			name: "shutdown only",
			yaml: `telemetry:
  metrics:
    output: local
    onShutdown: true
`,
			output: MetricOutputLocal,
			final:  true,
		},
		{
			name: "periodic and shutdown",
			yaml: `telemetry:
  metrics:
    output: local
    interval: 30s
    onShutdown: true
`,
			output:   MetricOutputLocal,
			interval: 30 * time.Second,
			final:    true,
		},
		{
			name: "unsupported exporter",
			yaml: `telemetry:
  metrics:
    output: otlp
`,
			wantError: true,
		},
		{
			name: "invalid interval",
			yaml: `telemetry:
  metrics:
    output: local
    interval: 1s
`,
			wantError: true,
		},
		{
			name: "unknown telemetry field",
			yaml: `telemetry:
  exporter: external
`,
			wantError: true,
		},
		{
			name: "unknown metrics field",
			yaml: `telemetry:
  metrics:
    endpoint: example.invalid
`,
			wantError: true,
		},
		{
			name:      "null telemetry",
			yaml:      "telemetry: null\n",
			wantError: true,
		},
		{
			name: "null metrics",
			yaml: `telemetry:
  metrics: null
`,
			wantError: true,
		},
		{
			name: "null interval",
			yaml: `telemetry:
  metrics:
    output: local
    interval: null
`,
			wantError: true,
		},
		{
			name:      "multiple documents",
			yaml:      "---\nversion: 1\n",
			wantError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			document := minimalCompiledConfig + tc.yaml

			compiled, err := DecodeCompiled(
				strings.NewReader(document),
			)

			assignments, legacyErr := Decode(
				strings.NewReader(document),
			)

			if tc.wantError {
				if err == nil || legacyErr == nil {
					t.Fatal("invalid configuration was accepted")
				}

				if compiled.Telemetry().Output() !=
					MetricOutputNone {
					t.Fatal("invalid configuration enabled telemetry")
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if legacyErr != nil {
				t.Fatal(legacyErr)
			}

			settings := compiled.Telemetry()

			if settings.Output() != tc.output ||
				settings.Interval() != tc.interval ||
				settings.OnShutdown() != tc.final {
				t.Fatalf("unexpected telemetry settings: %+v",
					settings)
			}

			if compiled.Assignments().Count() != 0 ||
				assignments.Count() != 0 {
				t.Fatal("telemetry changed VM authorization")
			}
		})
	}
}
