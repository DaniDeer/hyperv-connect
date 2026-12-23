package host

import (
	"errors"
	"testing"
)

func TestValidateNativeHostEnvironmentWindowsAMD64(t *testing.T) {
	err := validateNativeHostEnvironment()

	switch {
	case err == nil:
		t.Log("Native host environment prerequisites satisfied")

	case errors.Is(err, errHypervisorUnavailable),
		errors.Is(err, errHyperVManagementUnavailable),
		errors.Is(err, errHostEnvironmentUnavailable):
		t.Skipf("Native host prerequisites unavailable: %v", err)

	default:
		t.Fatalf("Unexpected native environment diagnostic: %v", err)
	}
}
