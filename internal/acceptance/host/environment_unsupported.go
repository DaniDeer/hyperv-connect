//go:build !windows || !amd64

package host

// observeNativeHostEnvironment rejects native host observation
// on unsupported executable platforms.
func observeNativeHostEnvironment() (hostEnvironmentObservation, error) {
	return hostEnvironmentObservation{}, errUnsupportedHostPlatform
}
