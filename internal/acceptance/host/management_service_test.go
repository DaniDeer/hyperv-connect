package host

import (
	"errors"
	"slices"
	"testing"
)

func TestObserveManagementService(t *testing.T) {
	const (
		managerHandle managementServiceHandle = 1
		serviceHandle managementServiceHandle = 2
	)

	tests := []struct {
		name      string
		running   bool
		failure   string
		want      bool
		wantError bool
		wantCalls []string
	}{
		{
			name:    "running_service",
			running: true,
			want:    true,
			wantCalls: []string{
				"open-manager",
				"open-service",
				"query-service",
				"close-service",
				"close-manager",
			},
		},
		{
			name: "stopped_service",
			wantCalls: []string{
				"open-manager",
				"open-service",
				"query-service",
				"close-service",
				"close-manager",
			},
		},
		{
			name:      "manager_acquisition_failure",
			failure:   "open-manager",
			wantError: true,
			wantCalls: []string{"open-manager"},
		},
		{
			name:      "invalid_manager_handle",
			failure:   "zero-manager",
			wantError: true,
			wantCalls: []string{"open-manager"},
		},
		{
			name:      "service_acquisition_failure",
			failure:   "open-service",
			wantError: true,
			wantCalls: []string{
				"open-manager",
				"open-service",
				"close-manager",
			},
		},
		{
			name:      "invalid_service_handle",
			failure:   "zero-service",
			wantError: true,
			wantCalls: []string{
				"open-manager",
				"open-service",
				"close-manager",
			},
		},
		{
			name:      "status_query_failure",
			running:   true,
			failure:   "query-service",
			wantError: true,
			wantCalls: []string{
				"open-manager",
				"open-service",
				"query-service",
				"close-service",
				"close-manager",
			},
		},
		{
			name:      "service_cleanup_failure",
			running:   true,
			failure:   "close-service",
			wantError: true,
			wantCalls: []string{
				"open-manager",
				"open-service",
				"query-service",
				"close-service",
				"close-manager",
			},
		},
		{
			name:      "manager_cleanup_failure",
			running:   true,
			failure:   "close-manager",
			wantError: true,
			wantCalls: []string{
				"open-manager",
				"open-service",
				"query-service",
				"close-service",
				"close-manager",
			},
		},
		{
			name:      "both_cleanup_operations_fail",
			running:   true,
			failure:   "close-both",
			wantError: true,
			wantCalls: []string{
				"open-manager",
				"open-service",
				"query-service",
				"close-service",
				"close-manager",
			},
		},
		{
			name:      "missing_manager_operation",
			failure:   "missing-manager",
			wantError: true,
		},
		{
			name:      "missing_service_operation",
			failure:   "missing-service",
			wantError: true,
		},
		{
			name:      "missing_query_operation",
			failure:   "missing-query",
			wantError: true,
		},
		{
			name:      "missing_cleanup_operation",
			failure:   "missing-close",
			wantError: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var calls []string

			underlyingError := errors.New(
				"sensitive underlying operating system error",
			)

			query := managementServiceQuery{
				openManager: func() (managementServiceHandle, error) {
					calls = append(calls, "open-manager")

					switch test.failure {
					case "open-manager":
						return 0, underlyingError

					case "zero-manager":
						return 0, nil

					default:
						return managerHandle, nil
					}
				},
				openService: func(manager managementServiceHandle) (
					managementServiceHandle,
					error,
				) {
					calls = append(calls, "open-service")

					if manager != managerHandle {
						t.Error("unexpected manager handle")
					}

					switch test.failure {
					case "open-service":
						return 0, underlyingError

					case "zero-service":
						return 0, nil

					default:
						return serviceHandle, nil
					}
				},
				queryRunning: func(service managementServiceHandle) (
					bool,
					error,
				) {
					calls = append(calls, "query-service")

					if service != serviceHandle {
						t.Error("unexpected service handle")
					}

					if test.failure == "query-service" {
						return test.running, underlyingError
					}

					return test.running, nil
				},
				closeHandle: func(handle managementServiceHandle) error {
					var operation string

					switch handle {
					case serviceHandle:
						operation = "close-service"

					case managerHandle:
						operation = "close-manager"

					default:
						t.Errorf("unexpected handle release: %d", handle)
						return underlyingError
					}

					calls = append(calls, operation)

					if test.failure == operation ||
						test.failure == "close-both" {
						return underlyingError
					}

					return nil
				},
			}

			switch test.failure {
			case "missing-manager":
				query.openManager = nil

			case "missing-service":
				query.openService = nil

			case "missing-query":
				query.queryRunning = nil

			case "missing-close":
				query.closeHandle = nil
			}

			got, err := observeManagementService(query)

			if !slices.Equal(calls, test.wantCalls) {
				t.Errorf(
					"query operations = %v, want %v",
					calls,
					test.wantCalls,
				)
			}

			if got != test.want {
				t.Errorf(
					"observeManagementService() = %t, want %t",
					got,
					test.want,
				)
			}

			if !test.wantError {
				if err != nil {
					t.Fatalf("observeManagementService() failed: %v", err)
				}

				return
			}

			if !errors.Is(err, errHostEnvironmentUnavailable) {
				t.Fatalf(
					"observeManagementService() error = %v, want %v",
					err,
					errHostEnvironmentUnavailable,
				)
			}

			if err.Error() != errHostEnvironmentUnavailable.Error() {
				t.Error("noncanonical management service diagnostics")
			}
		})
	}
}
