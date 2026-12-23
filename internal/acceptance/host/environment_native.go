package host

import "runtime"

// validateNativeHostEnvironment qualifies the current executable
// platform and its native host environment prerequisites.
func validateNativeHostEnvironment() error {
	return validateHostEnvironment(
		runtime.GOOS,
		runtime.GOARCH,
		observeNativeHostEnvironment,
	)
}
