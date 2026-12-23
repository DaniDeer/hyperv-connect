package host

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// windowsServiceAPI contains the native operations required
// for read-only observation of the local VMMS service.
type windowsServiceAPI struct {
	openManager func(*uint16, *uint16, uint32) (windows.Handle, error)
	openService func(windows.Handle, *uint16, uint32) (windows.Handle, error)
	queryStatus func(windows.Handle, *windows.SERVICE_STATUS_PROCESS) error
	closeHandle func(windows.Handle) error
}

// newWindowsManagementServiceQuery adapts native Windows
// operations to the qualified management service lifecycle.
func newWindowsManagementServiceQuery(
	api windowsServiceAPI,
) managementServiceQuery {
	if api.openManager == nil ||
		api.openService == nil ||
		api.queryStatus == nil ||
		api.closeHandle == nil {
		return managementServiceQuery{}
	}

	return managementServiceQuery{
		openManager: func() (managementServiceHandle, error) {
			manager, err := api.openManager(
				nil,
				nil,
				windows.SC_MANAGER_CONNECT,
			)

			return managementServiceHandle(manager), err
		},
		openService: func(
			manager managementServiceHandle,
		) (managementServiceHandle, error) {
			name, err := windows.UTF16PtrFromString("vmms")
			if err != nil {
				return 0, err
			}

			service, err := api.openService(
				windows.Handle(manager),
				name,
				windows.SERVICE_QUERY_STATUS,
			)

			return managementServiceHandle(service), err
		},
		queryRunning: func(service managementServiceHandle) (bool, error) {
			var status windows.SERVICE_STATUS_PROCESS

			if err := api.queryStatus(
				windows.Handle(service),
				&status,
			); err != nil {
				return false, err
			}

			return status.CurrentState == windows.SERVICE_RUNNING, nil
		},
		closeHandle: func(handle managementServiceHandle) error {
			return api.closeHandle(windows.Handle(handle))
		},
	}
}

// queryNativeManagementServiceStatus adapts the typed status
// structure to the native Windows API output buffer.
func queryNativeManagementServiceStatus(
	service windows.Handle,
	status *windows.SERVICE_STATUS_PROCESS,
) error {
	var bytesNeeded uint32

	const statusSize = uint32(
		unsafe.Sizeof(windows.SERVICE_STATUS_PROCESS{}),
	)

	// #nosec G103 -- Windows API requires a byte pointer to the typed status buffer.
	buffer := (*byte)(unsafe.Pointer(status))

	return windows.QueryServiceStatusEx(
		service,
		windows.SC_STATUS_PROCESS_INFO,
		buffer,
		statusSize,
		&bytesNeeded,
	)
}

// nativeManagementServiceRunning observes the local VMMS
// service using only the required query access rights.
func nativeManagementServiceRunning() (bool, error) {
	return observeManagementService(
		newWindowsManagementServiceQuery(windowsServiceAPI{
			openManager: windows.OpenSCManager,
			openService: windows.OpenService,
			queryStatus: queryNativeManagementServiceStatus,
			closeHandle: windows.CloseServiceHandle,
		}),
	)
}
