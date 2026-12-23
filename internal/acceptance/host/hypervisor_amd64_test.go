package host

import "testing"

// TestNativeHypervisorObservationSmoke verifies that native
// CPU observation can be executed in the current AMD64
// environment without assuming that a hypervisor is present.
func TestNativeHypervisorObservationSmoke(t *testing.T) {
	present := nativeHypervisorPresent()

	t.Logf("CPU-reported hypervisor presence: %t", present)
}
