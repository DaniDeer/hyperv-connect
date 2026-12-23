package profile

// GuestProfile contains guest acceptance configuration values.
type GuestProfile struct {
	ReportDirectory string
	Network         GuestNetworkProfile
	Probes          GuestProbesProfile
}

// validateGuestProfile validates guest settings without acquiring resources.
func validateGuestProfile(declared *declaredGuest) (GuestProfile, error) {
	if declared == nil {
		return GuestProfile{}, errGuestFields
	}

	directory := string(declared.ReportDirectory)
	if !validDirectorySetting(directory) {
		return GuestProfile{}, errProfileDirectory
	}

	network, err := validateGuestNetwork(declared.Network)
	if err != nil {
		return GuestProfile{}, err
	}

	probes, err := validateGuestProbes(declared.Probes)
	if err != nil {
		return GuestProfile{}, err
	}

	return GuestProfile{
		ReportDirectory: directory,
		Network:         network,
		Probes:          probes,
	}, nil
}
