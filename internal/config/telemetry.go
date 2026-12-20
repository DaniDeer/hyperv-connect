package config

import (
	"fmt"
	"time"
)

// MetricOutput controls the local diagnostic output.
// It does not change network policy or metric instrumentation.
type MetricOutput string

const (
	MetricOutputNone  MetricOutput = "none"
	MetricOutputLocal MetricOutput = "local"
)

const (
	minMetricInterval = 5 * time.Second
	maxMetricInterval = time.Hour
)

// TelemetryConfig defines declarative telemetry settings.
type TelemetryConfig struct {
	Metrics MetricsConfig `yaml:"metrics"`
	Logging LoggingConfig `yaml:"logging"`
}

// MetricsConfig controls local metric snapshot output.
type MetricsConfig struct {
	Output     MetricOutput `yaml:"output"`
	Interval   string       `yaml:"interval"`
	OnShutdown bool         `yaml:"onShutdown"`
}

// TelemetrySettings contains validated runtime settings.
//
// Its zero value disables metric snapshot output and
// enables INFO-level console logging.
type TelemetrySettings struct {
	output     MetricOutput
	interval   time.Duration
	onShutdown bool
	logging    LoggingSettings
}

func (s TelemetrySettings) Output() MetricOutput {
	if s.output == "" {
		return MetricOutputNone
	}

	return s.output
}

func (s TelemetrySettings) Interval() time.Duration {
	return s.interval
}

func (s TelemetrySettings) OnShutdown() bool {
	return s.onShutdown
}

// Logging returns the validated host logging settings.
func (s TelemetrySettings) Logging() LoggingSettings {
	return s.logging
}

// Compile validates telemetry configuration without starting
// collectors, workers or exporters.
func (c TelemetryConfig) Compile() (TelemetrySettings, error) {
	output := c.Metrics.Output

	if output == "" {
		output = MetricOutputNone
	}

	switch output {
	case MetricOutputNone, MetricOutputLocal:
	default:
		return TelemetrySettings{}, fmt.Errorf(
			"unsupported metrics output: %q",
			output,
		)
	}

	var interval time.Duration

	if c.Metrics.Interval != "" {
		parsed, err := time.ParseDuration(
			c.Metrics.Interval,
		)
		if err != nil {
			return TelemetrySettings{}, fmt.Errorf(
				"invalid metrics interval: %w",
				err,
			)
		}

		interval = parsed
	}

	if interval != 0 &&
		(interval < minMetricInterval ||
			interval > maxMetricInterval) {
		return TelemetrySettings{}, fmt.Errorf(
			"metrics interval must be zero or between %s and %s",
			minMetricInterval,
			maxMetricInterval,
		)
	}

	switch output {
	case MetricOutputNone:
		if interval != 0 || c.Metrics.OnShutdown {
			return TelemetrySettings{}, fmt.Errorf(
				"metrics output is disabled but collection is configured",
			)
		}

	case MetricOutputLocal:
		if interval == 0 && !c.Metrics.OnShutdown {
			return TelemetrySettings{}, fmt.Errorf(
				"local metrics output requires an interval or shutdown collection",
			)
		}
	}

	logging, err := c.Logging.Compile()
	if err != nil {
		return TelemetrySettings{}, fmt.Errorf(
			"logging configuration: %w",
			err,
		)
	}

	if output == MetricOutputLocal && !logging.allowsInfo() {
		return TelemetrySettings{}, fmt.Errorf(
			"local metric output requires an INFO-enabled logging sink",
		)
	}

	return TelemetrySettings{
		output:     output,
		interval:   interval,
		onShutdown: c.Metrics.OnShutdown,
		logging:    logging,
	}, nil
}
