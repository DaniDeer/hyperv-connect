package host

import (
	"slices"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsManagementServiceQuery(t *testing.T) {
	const (
		managerHandle windows.Handle = 1
		serviceHandle windows.Handle = 2
	)

	tests := []struct {
		name  string
		state uint32
		want  bool
	}{
		{
			name:  "running_service",
			state: windows.SERVICE_RUNNING,
			want:  true,
		},
		{
			name:  "stopped_service",
			state: windows.SERVICE_STOPPED,
		},
		{
			name:  "starting_service",
			state: windows.SERVICE_START_PENDING,
		},
		{
			name:  "stopping_service",
			state: windows.SERVICE_STOP_PENDING,
		},
		{
			name:  "paused_service",
			state: windows.SERVICE_PAUSED,
		},
		{
			name:  "unknown_service_state",
			state: 0xffffffff,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var calls []string

			api := windowsServiceAPI{
				openManager: func(
					machineName *uint16,
					databaseName *uint16,
					access uint32,
				) (windows.Handle, error) {
					calls = append(calls, "open-manager")

					if machineName != nil {
						t.Error("SCM query must target the local computer")
					}

					if databaseName != nil {
						t.Error("SCM query must use the active service database")
					}

					if access != windows.SC_MANAGER_CONNECT {
						t.Errorf("unexpected SCM access rights: %#x", access)
					}

					return managerHandle, nil
				},
				openService: func(
					manager windows.Handle,
					serviceName *uint16,
					access uint32,
				) (windows.Handle, error) {
					calls = append(calls, "open-service")

					if manager != managerHandle {
						t.Error("unexpected SCM handle")
					}

					if windows.UTF16PtrToString(serviceName) != "vmms" {
						t.Error("unexpected Windows service name")
					}

					if access != windows.SERVICE_QUERY_STATUS {
						t.Errorf("unexpected service access rights: %#x", access)
					}

					return serviceHandle, nil
				},
				queryStatus: func(
					service windows.Handle,
					status *windows.SERVICE_STATUS_PROCESS,
				) error {
					calls = append(calls, "query-service")

					if service != serviceHandle {
						t.Error("unexpected service handle")
					}

					status.CurrentState = test.state

					return nil
				},
				closeHandle: func(handle windows.Handle) error {
					switch handle {
					case serviceHandle:
						calls = append(calls, "close-service")

					case managerHandle:
						calls = append(calls, "close-manager")

					default:
						t.Errorf("unexpected handle release: %d", handle)
					}

					return nil
				},
			}

			got, err := observeManagementService(
				newWindowsManagementServiceQuery(api),
			)
			if err != nil {
				t.Fatalf("Windows management service query failed: %v", err)
			}

			if got != test.want {
				t.Errorf(
					"management service state = %t, want %t",
					got,
					test.want,
				)
			}

			wantCalls := []string{
				"open-manager",
				"open-service",
				"query-service",
				"close-service",
				"close-manager",
			}

			if !slices.Equal(calls, wantCalls) {
				t.Errorf(
					"Windows service operations = %v, want %v",
					calls,
					wantCalls,
				)
			}
		})
	}
}
