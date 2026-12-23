package host

import (
	"errors"
	"testing"
)

func TestValidateHostEnvironment(t *testing.T) {
	ready := hostEnvironmentObservation{
		hypervisorPresent:        true,
		managementServiceRunning: true,
	}

	tests := []struct {
		name         string
		goos         string
		goarch       string
		observation  hostEnvironmentObservation
		probeError   error
		missingProbe bool
		wantCalls    int
		want         error
	}{
		{
			name:        "supported_windows_environment",
			goos:        "windows",
			goarch:      "amd64",
			observation: ready,
			wantCalls:   1,
		},
		{
			name:        "unsupported_linux_platform",
			goos:        "linux",
			goarch:      "amd64",
			observation: ready,
			want:        errUnsupportedHostPlatform,
		},
		{
			name:        "unsupported_darwin_platform",
			goos:        "darwin",
			goarch:      "amd64",
			observation: ready,
			want:        errUnsupportedHostPlatform,
		},
		{
			name:        "unsupported_windows_arm64",
			goos:        "windows",
			goarch:      "arm64",
			observation: ready,
			want:        errUnsupportedHostPlatform,
		},
		{
			name:        "unsupported_windows_386",
			goos:        "windows",
			goarch:      "386",
			observation: ready,
			want:        errUnsupportedHostPlatform,
		},
		{
			name:        "missing_platform",
			observation: ready,
			want:        errUnsupportedHostPlatform,
		},
		{
			name:         "unsupported_platform_without_probe",
			goos:         "linux",
			goarch:       "amd64",
			missingProbe: true,
			want:         errUnsupportedHostPlatform,
		},
		{
			name:   "missing_hypervisor",
			goos:   "windows",
			goarch: "amd64",
			observation: hostEnvironmentObservation{
				managementServiceRunning: true,
			},
			wantCalls: 1,
			want:      errHypervisorUnavailable,
		},
		{
			name:   "inactive_management_service",
			goos:   "windows",
			goarch: "amd64",
			observation: hostEnvironmentObservation{
				hypervisorPresent: true,
			},
			wantCalls: 1,
			want:      errHyperVManagementUnavailable,
		},
		{
			name:      "zero_environment_observation",
			goos:      "windows",
			goarch:    "amd64",
			wantCalls: 1,
			want:      errHypervisorUnavailable,
		},
		{
			name:         "missing_native_probe",
			goos:         "windows",
			goarch:       "amd64",
			missingProbe: true,
			want:         errHostEnvironmentUnavailable,
		},
		{
			name:       "native_observation_failure",
			goos:       "windows",
			goarch:     "amd64",
			probeError: errors.New("sensitive underlying environment failure"),
			wantCalls:  1,
			want:       errHostEnvironmentUnavailable,
		},
		{
			name:        "positive_observation_with_failure",
			goos:        "windows",
			goarch:      "amd64",
			observation: ready,
			probeError:  errors.New("incomplete environment observation"),
			wantCalls:   1,
			want:        errHostEnvironmentUnavailable,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			calls := 0

			var probe hostEnvironmentProbe

			if !test.missingProbe {
				probe = func() (hostEnvironmentObservation, error) {
					calls++

					return test.observation, test.probeError
				}
			}

			err := validateHostEnvironment(
				test.goos,
				test.goarch,
				probe,
			)

			if calls != test.wantCalls {
				t.Errorf(
					"environment probe calls = %d, want %d",
					calls,
					test.wantCalls,
				)
			}

			if test.want == nil {
				if err != nil {
					t.Fatalf("validateHostEnvironment() failed: %v", err)
				}

				return
			}

			if !errors.Is(err, test.want) {
				t.Fatalf(
					"validateHostEnvironment() error = %v, want %v",
					err,
					test.want,
				)
			}

			if err.Error() != test.want.Error() {
				t.Error("noncanonical environment validation diagnostics")
			}
		})
	}
}
