//go:build !windows || !amd64

package host

import (
	"errors"
	"testing"
)

func TestObserveNativeHostEnvironmentUnsupported(t *testing.T) {
	got, err := observeNativeHostEnvironment()

	if !errors.Is(err, errUnsupportedHostPlatform) {
		t.Fatalf("unexpected unsupported platform observation error: %v", err)
	}

	if got != (hostEnvironmentObservation{}) {
		t.Error("unsupported platform returned environment observations")
	}
}

func TestValidateNativeHostEnvironmentUnsupported(t *testing.T) {
	err := validateNativeHostEnvironment()

	if !errors.Is(err, errUnsupportedHostPlatform) {
		t.Fatalf("unexpected unsupported platform validation error: %v", err)
	}

	if err.Error() != errUnsupportedHostPlatform.Error() {
		t.Error("noncanonical unsupported platform diagnostics")
	}
}
