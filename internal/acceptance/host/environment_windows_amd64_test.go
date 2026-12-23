package host

import (
	"errors"
	"testing"
)

// TestNativeWindowsEnvironmentObservationSmoke observes the
// current Windows environment without assuming that Hyper-V
// is available on every Windows test host.
func TestNativeWindowsEnvironmentObservationSmoke(t *testing.T) {
	observation, err := observeNativeHostEnvironment()

	if err != nil {
		if !errors.Is(err, errHostEnvironmentUnavailable) {
			t.Fatalf("unexpected native environment observation error: %v", err)
		}

		if observation != (hostEnvironmentObservation{}) {
			t.Fatal("failed observation returned a partial environment")
		}

		t.Skip("native host prerequisites could not be observed")
	}

	t.Logf(
		"Hypervisor present: %t; VMMS running: %t",
		observation.hypervisorPresent,
		observation.managementServiceRunning,
	)
}
