package config

import (
	"fmt"
	"strings"

	"github.com/DaniDeer/hyperv-connect/internal/policy"

	"github.com/Microsoft/go-winio/pkg/guid"
)

// Assignments contains the compiled network policies
// of explicitly configured virtual machines.
//
// Its zero value authorizes no virtual machines.
// Assignments are immutable after compilation.
type Assignments struct {
	virtualMachines map[guid.GUID]policy.Policy
}

// CompileAssignments validates the complete configuration,
// compiles each network policy once, and resolves VM assignments.
func (c Config) CompileAssignments() (Assignments, error) {
	if c.Version != CurrentVersion {
		return Assignments{}, fmt.Errorf(
			"unsupported configuration version: %d",
			c.Version,
		)
	}

	policies := make(
		map[string]policy.Policy,
		len(c.Policies),
	)

	for name, network := range c.Policies {
		if strings.TrimSpace(name) == "" ||
			strings.TrimSpace(name) != name {
			return Assignments{}, fmt.Errorf(
				"invalid policy name: %q",
				name,
			)
		}

		compiled, err := network.Compile()
		if err != nil {
			return Assignments{}, fmt.Errorf(
				"policy %q: %w",
				name,
				err,
			)
		}

		policies[name] = compiled
	}

	assignments := Assignments{
		virtualMachines: make(
			map[guid.GUID]policy.Policy,
			len(c.Connections.VirtualMachines),
		),
	}

	for i, vm := range c.Connections.VirtualMachines {
		id, err := guid.FromString(vm.ID)
		if err != nil || id == (guid.GUID{}) {
			return Assignments{}, fmt.Errorf(
				"virtual machine %d: invalid VM ID %q",
				i+1,
				vm.ID,
			)
		}

		if _, exists := assignments.virtualMachines[id]; exists {
			return Assignments{}, fmt.Errorf(
				"duplicate virtual machine ID: %s",
				vm.ID,
			)
		}

		if strings.TrimSpace(vm.Policy) == "" {
			return Assignments{}, fmt.Errorf(
				"virtual machine %q: missing policy assignment",
				vm.ID,
			)
		}

		compiled, exists := policies[vm.Policy]
		if !exists {
			return Assignments{}, fmt.Errorf(
				"virtual machine %q: unknown policy %q",
				vm.ID,
				vm.Policy,
			)
		}

		assignments.virtualMachines[id] = compiled
	}

	return assignments, nil
}

// PolicyForVM returns the network policy assigned to a VM.
// An unknown virtual machine is not authorized.
func (a Assignments) PolicyForVM(
	id guid.GUID,
) (policy.Policy, bool) {
	p, exists := a.virtualMachines[id]
	return p, exists
}

// Count returns the number of configured virtual machines.
func (a Assignments) Count() int {
	return len(a.virtualMachines)
}
