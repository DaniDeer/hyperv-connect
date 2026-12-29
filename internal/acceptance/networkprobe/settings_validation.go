package networkprobe

// Valid verifies the external probe configuration without
// acquiring sockets or performing network observations.
func (settings ExternalProbeSettings) Valid() bool {
	return settings.valid()
}

// Valid verifies the local connectivity configuration without
// acquiring sockets or performing network observations.
func (settings LocalConnectivitySettings) Valid() bool {
	return settings.valid()
}
