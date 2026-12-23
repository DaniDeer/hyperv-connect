package host

import (
	"errors"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/config"
)

func acceptanceTelemetryConfig() config.TelemetryConfig {
	return config.TelemetryConfig{
		Logging: config.LoggingConfig{
			Console: config.ConsoleLoggingConfig{
				Level: "info",
			},
			File: &config.FileLoggingConfig{
				Path:  "host-managed.jsonl",
				Level: "info",
			},
		},
		Metrics: config.MetricsConfig{
			Output:     config.MetricOutputLocal,
			Interval:   "10s",
			OnShutdown: true,
		},
	}
}

func TestValidateTelemetryPrerequisitesValid(t *testing.T) {
	tests := []struct {
		name      string
		configure func(*config.TelemetryConfig)
	}{
		{
			name: "info_logging",
		},
		{
			name: "debug_logging",
			configure: func(c *config.TelemetryConfig) {
				c.Logging.Console.Level = "debug"
				c.Logging.File.Level = "debug"
			},
		},
		{
			name: "default_info_levels",
			configure: func(c *config.TelemetryConfig) {
				c.Logging.Console.Level = ""
				c.Logging.File.Level = ""
			},
		},
		{
			name: "mixed_debug_and_info",
			configure: func(c *config.TelemetryConfig) {
				c.Logging.Console.Level = "debug"
			},
		},
		{
			name: "alternative_periodic_interval",
			configure: func(c *config.TelemetryConfig) {
				c.Metrics.Interval = "5s"
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			declared := acceptanceTelemetryConfig()

			if test.configure != nil {
				test.configure(&declared)
			}

			settings, err := declared.Compile()
			if err != nil {
				t.Fatalf("production configuration compilation failed: %v", err)
			}

			if err := validateTelemetryPrerequisites(settings); err != nil {
				t.Fatalf("validateTelemetryPrerequisites() failed: %v", err)
			}
		})
	}
}

func TestValidateTelemetryPrerequisitesInvalid(t *testing.T) {
	tests := []struct {
		name      string
		configure func(*config.TelemetryConfig)
		want      error
	}{
		{
			name: "disabled_console_logging",
			configure: func(c *config.TelemetryConfig) {
				enabled := false
				c.Logging.Console.Enabled = &enabled
			},
			want: errConsoleEvidenceUnavailable,
		},
		{
			name: "console_warn_level",
			configure: func(c *config.TelemetryConfig) {
				c.Logging.Console.Level = "warn"
			},
			want: errConsoleEvidenceUnavailable,
		},
		{
			name: "console_error_level",
			configure: func(c *config.TelemetryConfig) {
				c.Logging.Console.Level = "error"
			},
			want: errConsoleEvidenceUnavailable,
		},
		{
			name: "disabled_file_logging",
			configure: func(c *config.TelemetryConfig) {
				c.Logging.File = nil
			},
			want: errFileEvidenceUnavailable,
		},
		{
			name: "file_warn_level",
			configure: func(c *config.TelemetryConfig) {
				c.Logging.File.Level = "warn"
			},
			want: errFileEvidenceUnavailable,
		},
		{
			name: "file_error_level",
			configure: func(c *config.TelemetryConfig) {
				c.Logging.File.Level = "error"
			},
			want: errFileEvidenceUnavailable,
		},
		{
			name: "disabled_local_metrics",
			configure: func(c *config.TelemetryConfig) {
				c.Metrics = config.MetricsConfig{
					Output: config.MetricOutputNone,
				}
			},
			want: errLocalMetricsUnavailable,
		},
		{
			name: "shutdown_only_metrics",
			configure: func(c *config.TelemetryConfig) {
				c.Metrics.Interval = ""
			},
			want: errPeriodicMetricsUnavailable,
		},
		{
			name: "periodic_only_metrics",
			configure: func(c *config.TelemetryConfig) {
				c.Metrics.OnShutdown = false
			},
			want: errShutdownMetricsUnavailable,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			declared := acceptanceTelemetryConfig()
			test.configure(&declared)

			settings, err := declared.Compile()
			if err != nil {
				t.Fatalf("production configuration compilation failed: %v", err)
			}

			err = validateTelemetryPrerequisites(settings)

			if !errors.Is(err, test.want) {
				t.Fatalf(
					"validateTelemetryPrerequisites() error = %v, want %v",
					err,
					test.want,
				)
			}

			if err.Error() != test.want.Error() {
				t.Error("noncanonical telemetry prerequisite diagnostics")
			}
		})
	}
}

func TestValidateTelemetryPrerequisitesZeroSettings(t *testing.T) {
	err := validateTelemetryPrerequisites(config.TelemetrySettings{})

	if !errors.Is(err, errFileEvidenceUnavailable) {
		t.Fatalf(
			"validateTelemetryPrerequisites() error = %v, want %v",
			err,
			errFileEvidenceUnavailable,
		)
	}
}
