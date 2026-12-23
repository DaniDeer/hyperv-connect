package host

import (
	"errors"
	"slices"
	"testing"
)

func TestObserveHostEnvironment(t *testing.T) {
	tests := []struct {
		name              string
		hypervisorPresent bool
		serviceRunning    bool
		serviceError      error
		missingHypervisor bool
		missingService    bool
		wantError         bool
		wantCalls         []string
	}{
		{
			name:              "complete_environment",
			hypervisorPresent: true,
			serviceRunning:    true,
			wantCalls:         []string{"hypervisor", "service"},
		},
		{
			name:           "hypervisor_absent",
			serviceRunning: true,
			wantCalls:      []string{"hypervisor", "service"},
		},
		{
			name:              "management_service_inactive",
			hypervisorPresent: true,
			wantCalls:         []string{"hypervisor", "service"},
		},
		{
			name:      "both_prerequisites_absent",
			wantCalls: []string{"hypervisor", "service"},
		},
		{
			name:              "management_service_observation_failure",
			hypervisorPresent: true,
			serviceError:      errors.New("sensitive operating system failure"),
			wantError:         true,
			wantCalls:         []string{"hypervisor", "service"},
		},
		{
			name:              "positive_service_state_with_error",
			hypervisorPresent: true,
			serviceRunning:    true,
			serviceError:      errors.New("service observation cleanup failure"),
			wantError:         true,
			wantCalls:         []string{"hypervisor", "service"},
		},
		{
			name:              "missing_hypervisor_observer",
			missingHypervisor: true,
			wantError:         true,
		},
		{
			name:           "missing_service_observer",
			missingService: true,
			wantError:      true,
		},
		{
			name:              "missing_both_observers",
			missingHypervisor: true,
			missingService:    true,
			wantError:         true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var calls []string

			var hypervisor func() bool
			var service func() (bool, error)

			if !test.missingHypervisor {
				hypervisor = func() bool {
					calls = append(calls, "hypervisor")
					return test.hypervisorPresent
				}
			}

			if !test.missingService {
				service = func() (bool, error) {
					calls = append(calls, "service")
					return test.serviceRunning, test.serviceError
				}
			}

			got, err := observeHostEnvironment(hypervisor, service)

			if !slices.Equal(calls, test.wantCalls) {
				t.Errorf(
					"observation operations = %v, want %v",
					calls,
					test.wantCalls,
				)
			}

			if test.wantError {
				if !errors.Is(err, errHostEnvironmentUnavailable) {
					t.Fatalf(
						"observeHostEnvironment() returned unexpected error: %v",
						err,
					)
				}

				if err.Error() != errHostEnvironmentUnavailable.Error() {
					t.Error("noncanonical environment observation diagnostics")
				}

				if got != (hostEnvironmentObservation{}) {
					t.Error("partial environment observation returned")
				}

				return
			}

			if err != nil {
				t.Fatalf("observeHostEnvironment() failed: %v", err)
			}

			want := hostEnvironmentObservation{
				hypervisorPresent:        test.hypervisorPresent,
				managementServiceRunning: test.serviceRunning,
			}

			if got != want {
				t.Errorf(
					"observeHostEnvironment() = %+v, want %+v",
					got,
					want,
				)
			}
		})
	}
}
