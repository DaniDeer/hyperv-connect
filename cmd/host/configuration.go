package main

import (
	"fmt"

	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/policy"

	"github.com/Microsoft/go-winio/pkg/guid"
)

// hostConfiguration resolves authorized virtual machines
// and their assigned network policies.
type hostConfiguration struct {
	telemetry    config.TelemetrySettings
	resources    config.ResourceSettings
	assignments  config.Assignments
	legacyVM     guid.GUID
	legacyPolicy policy.Policy
	declarative  bool
}

// loadHostConfiguration loads either a declarative configuration
// or the legacy single-VM configuration.
func loadHostConfiguration(
	path string,
	vmID string,
	destination string,
) (hostConfiguration, error) {
	if path != "" {
		if vmID != "" || destination != "" {
			return hostConfiguration{}, fmt.Errorf(
				"-config cannot be combined with -vm-id or -allow-tcp",
			)
		}

		compiled, err := config.LoadCompiled(path)
		if err != nil {
			return hostConfiguration{}, err
		}

		assignments := compiled.Assignments()

		if assignments.Count() == 0 {
			return hostConfiguration{}, fmt.Errorf(
				"configuration contains no authorized virtual machines",
			)
		}

		return hostConfiguration{
			assignments: assignments,
			telemetry:   compiled.Telemetry(),
			resources:   compiled.Resources(),
			declarative: true,
		}, nil
	}

	vm, err := guid.FromString(vmID)
	if err != nil {
		return hostConfiguration{}, fmt.Errorf(
			"invalid VM ID: %w",
			err,
		)
	}

	if vm == (guid.GUID{}) {
		return hostConfiguration{}, fmt.Errorf(
			"zero VM ID is not supported",
		)
	}

	p, err := policy.New(destination)
	if err != nil {
		return hostConfiguration{}, fmt.Errorf(
			"invalid access policy: %w",
			err,
		)
	}

	return hostConfiguration{
		legacyVM:     vm,
		legacyPolicy: p,
	}, nil
}

// PolicyForVM resolves the network policy of an authorized VM.
func (c hostConfiguration) PolicyForVM(
	id guid.GUID,
) (policy.Policy, bool) {
	if c.declarative {
		return c.assignments.PolicyForVM(id)
	}

	if id == (guid.GUID{}) || id != c.legacyVM {
		return policy.Policy{}, false
	}

	return c.legacyPolicy, true
}

// Count returns the number of authorized virtual machines.
func (c hostConfiguration) Count() int {
	if c.declarative {
		return c.assignments.Count()
	}

	if c.legacyVM == (guid.GUID{}) {
		return 0
	}

	return 1
}

// Telemetry returns the validated operational settings.
// Legacy CLI configuration disables diagnostic output.
func (c hostConfiguration) Telemetry() config.TelemetrySettings {
	return c.telemetry
}

// Resources returns the validated per-runtime resource settings.
func (c hostConfiguration) Resources() config.ResourceSettings {
	return c.resources
}
