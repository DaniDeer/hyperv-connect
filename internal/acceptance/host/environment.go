package host

import "errors"

var (
	errUnsupportedHostPlatform = errors.New(
		"host preflight: unsupported host platform",
	)

	errHostEnvironmentUnavailable = errors.New(
		"host preflight: host environment unavailable",
	)

	errHypervisorUnavailable = errors.New(
		"host preflight: hypervisor unavailable",
	)

	errHyperVManagementUnavailable = errors.New(
		"host preflight: Hyper-V management service unavailable",
	)
)

// hostEnvironmentObservation contains independently observed
// host environment prerequisites.
type hostEnvironmentObservation struct {
	hypervisorPresent        bool
	managementServiceRunning bool
}

// hostEnvironmentProbe observes native host prerequisites
// without starting or modifying managed resources.
type hostEnvironmentProbe func() (hostEnvironmentObservation, error)

// validateHostEnvironment validates the supported executable
// platform and independently observed environment prerequisites.
//
// Unsupported platforms must not invoke the native probe.
func validateHostEnvironment(
	goos string,
	goarch string,
	probe hostEnvironmentProbe,
) error {
	if goos != "windows" || goarch != "amd64" {
		return errUnsupportedHostPlatform
	}

	if probe == nil {
		return errHostEnvironmentUnavailable
	}

	observation, err := probe()
	if err != nil {
		return errHostEnvironmentUnavailable
	}

	if !observation.hypervisorPresent {
		return errHypervisorUnavailable
	}

	if !observation.managementServiceRunning {
		return errHyperVManagementUnavailable
	}

	return nil
}
