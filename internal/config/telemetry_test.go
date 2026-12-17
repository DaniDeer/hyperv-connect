package config

import (
	"testing"
	"time"
)

func TestTelemetrySettingsZeroValue(t *testing.T) {
	var settings TelemetrySettings

	if settings.Output() != MetricOutputNone ||
		settings.Interval() != 0 ||
		settings.OnShutdown() {
		t.Fatal("zero value must disable diagnostic output")
	}
}

func TestTelemetryConfigurationCompile(t *testing.T) {
	tests := []struct {
		name       string
		config     MetricsConfig
		wantOutput MetricOutput
		wantPeriod time.Duration
		wantFinal  bool
		wantError  bool
	}{
		{
			name:       "omitted configuration",
			wantOutput: MetricOutputNone,
		},
		{
			name: "explicit disabled",
			config: MetricsConfig{
				Output:   MetricOutputNone,
				Interval: "0s",
			},
			wantOutput: MetricOutputNone,
		},
		{
			name: "shutdown only",
			config: MetricsConfig{
				Output:     MetricOutputLocal,
				OnShutdown: true,
			},
			wantOutput: MetricOutputLocal,
			wantFinal:  true,
		},
		{
			name: "periodic only",
			config: MetricsConfig{
				Output:   MetricOutputLocal,
				Interval: "30s",
			},
			wantOutput: MetricOutputLocal,
			wantPeriod: 30 * time.Second,
		},
		{
			name: "periodic and shutdown",
			config: MetricsConfig{
				Output:     MetricOutputLocal,
				Interval:   "30s",
				OnShutdown: true,
			},
			wantOutput: MetricOutputLocal,
			wantPeriod: 30 * time.Second,
			wantFinal:  true,
		},
		{
			name: "minimum interval",
			config: MetricsConfig{
				Output:   MetricOutputLocal,
				Interval: "5s",
			},
			wantOutput: MetricOutputLocal,
			wantPeriod: 5 * time.Second,
		},
		{
			name: "maximum interval",
			config: MetricsConfig{
				Output:   MetricOutputLocal,
				Interval: "1h",
			},
			wantOutput: MetricOutputLocal,
			wantPeriod: time.Hour,
		},
		{
			name: "unsupported exporter",
			config: MetricsConfig{
				Output: "otlp",
			},
			wantError: true,
		},
		{
			name: "invalid interval",
			config: MetricsConfig{
				Output:   MetricOutputLocal,
				Interval: "invalid",
			},
			wantError: true,
		},
		{
			name: "negative interval",
			config: MetricsConfig{
				Output:   MetricOutputLocal,
				Interval: "-5s",
			},
			wantError: true,
		},
		{
			name: "interval below minimum",
			config: MetricsConfig{
				Output:   MetricOutputLocal,
				Interval: "4999ms",
			},
			wantError: true,
		},
		{
			name: "interval above maximum",
			config: MetricsConfig{
				Output:   MetricOutputLocal,
				Interval: "61m",
			},
			wantError: true,
		},
		{
			name: "disabled with periodic output",
			config: MetricsConfig{
				Output:   MetricOutputNone,
				Interval: "30s",
			},
			wantError: true,
		},
		{
			name: "disabled with shutdown output",
			config: MetricsConfig{
				Output:     MetricOutputNone,
				OnShutdown: true,
			},
			wantError: true,
		},
		{
			name: "implicit disabled with interval",
			config: MetricsConfig{
				Interval: "30s",
			},
			wantError: true,
		},
		{
			name: "local without collection",
			config: MetricsConfig{
				Output: MetricOutputLocal,
			},
			wantError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			settings, err := (TelemetryConfig{
				Metrics: tc.config,
			}).Compile()

			if tc.wantError {
				if err == nil {
					t.Fatal("expected configuration error")
				}

				if settings != (TelemetrySettings{}) {
					t.Fatal("invalid configuration returned active settings")
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if settings.Output() != tc.wantOutput ||
				settings.Interval() != tc.wantPeriod ||
				settings.OnShutdown() != tc.wantFinal {
				t.Fatalf("unexpected settings: %+v", settings)
			}
		})
	}
}
