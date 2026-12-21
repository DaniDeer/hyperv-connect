package config

import "fmt"

// CompiledConfig contains the validated host configuration.
//
// Network authorization and operational telemetry remain
// separate configuration concerns.
type CompiledConfig struct {
	assignments Assignments
	telemetry   TelemetrySettings
	resources   ResourceSettings
}

// Assignments returns the compiled VM policy assignments.
func (c CompiledConfig) Assignments() Assignments {
	return c.assignments
}

// Telemetry returns the validated operational settings.
func (c CompiledConfig) Telemetry() TelemetrySettings {
	return c.telemetry
}

// Resources returns the validated runtime resource settings.
func (c CompiledConfig) Resources() ResourceSettings {
	return c.resources
}

// Compile validates all declarative configuration sections.
func (c Config) Compile() (CompiledConfig, error) {
	assignments, err := c.CompileAssignments()
	if err != nil {
		return CompiledConfig{}, err
	}

	telemetry, err := c.Telemetry.Compile()
	if err != nil {
		return CompiledConfig{}, fmt.Errorf(
			"telemetry configuration: %w",
			err,
		)
	}

	resources, err := c.Resources.Compile()
	if err != nil {
		return CompiledConfig{}, fmt.Errorf(
			"resource configuration: %w",
			err,
		)
	}

	return CompiledConfig{
		assignments: assignments,
		telemetry:   telemetry,
		resources:   resources,
	}, nil
}
