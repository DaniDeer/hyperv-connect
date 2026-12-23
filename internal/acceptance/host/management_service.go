package host

// managementServiceHandle represents a temporary native
// service observation handle.
type managementServiceHandle uintptr

// managementServiceQuery provides the operations necessary
// to observe the local Hyper-V management service.
//
// Successful acquisition transfers handle ownership to
// the query lifecycle. Failed acquisition transfers no ownership.
type managementServiceQuery struct {
	openManager  func() (managementServiceHandle, error)
	openService  func(managementServiceHandle) (managementServiceHandle, error)
	queryRunning func(managementServiceHandle) (bool, error)
	closeHandle  func(managementServiceHandle) error
}

// observeManagementService observes the service state and
// releases all successfully acquired handles.
//
// Observation or cleanup failure prevents a successful result.
func observeManagementService(
	query managementServiceQuery,
) (running bool, err error) {
	if query.openManager == nil ||
		query.openService == nil ||
		query.queryRunning == nil ||
		query.closeHandle == nil {
		return false, errHostEnvironmentUnavailable
	}

	release := func(handle managementServiceHandle) {
		if closeErr := query.closeHandle(handle); closeErr != nil {
			running = false
			err = errHostEnvironmentUnavailable
		}
	}

	manager, acquireErr := query.openManager()
	if acquireErr != nil || manager == 0 {
		return false, errHostEnvironmentUnavailable
	}

	defer release(manager)

	service, acquireErr := query.openService(manager)
	if acquireErr != nil || service == 0 {
		return false, errHostEnvironmentUnavailable
	}

	defer release(service)

	running, err = query.queryRunning(service)
	if err != nil {
		return false, errHostEnvironmentUnavailable
	}

	return running, nil
}
