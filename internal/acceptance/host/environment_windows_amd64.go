package host

// observeNativeHostEnvironment observes the required native
// Windows AMD64 host environment prerequisites.
func observeNativeHostEnvironment() (hostEnvironmentObservation, error) {
	return observeHostEnvironment(
		nativeHypervisorPresent,
		nativeManagementServiceRunning,
	)
}
