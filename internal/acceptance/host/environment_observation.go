package host

// observeHostEnvironment composes independent CPU and
// management service observations.
//
// Failed observation returns no partially observed environment.
func observeHostEnvironment(
	hypervisorPresent func() bool,
	managementServiceRunning func() (bool, error),
) (hostEnvironmentObservation, error) {
	if hypervisorPresent == nil ||
		managementServiceRunning == nil {
		return hostEnvironmentObservation{}, errHostEnvironmentUnavailable
	}

	present := hypervisorPresent()

	running, err := managementServiceRunning()
	if err != nil {
		return hostEnvironmentObservation{}, errHostEnvironmentUnavailable
	}

	return hostEnvironmentObservation{
		hypervisorPresent:        present,
		managementServiceRunning: running,
	}, nil
}
