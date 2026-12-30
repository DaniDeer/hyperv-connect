package host

import (
	"errors"
	"strings"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

var errInvalidHostLifecycle = errors.New(
	"host readiness: invalid lifecycle evidence",
)

type hostLifecyclePhase uint8

const (
	hostLifecycleEmpty hostLifecyclePhase = iota
	hostLifecycleStarted
	hostLifecycleWaiting
	hostLifecycleConnected
	hostLifecycleRuntimeReady
	hostLifecycleRuntimeStopped
	hostLifecycleRuntimeCleaned
	hostLifecycleRewaiting
	hostLifecycleReconnected
	hostLifecycleRecovered
	hostLifecycleInitialRejected
	hostLifecycleRecoveryRejected
)

type hostLifecycle struct {
	phase      hostLifecyclePhase
	instanceID string
	vmID       string
	runtimeID  uint64
}

func evaluateHostLifecycle(
	snapshot evidence.Snapshot,
) (hostLifecycle, error) {
	var lifecycle hostLifecycle

	if err := snapshot.VisitRecords(lifecycle.observeRecord); err != nil {
		return hostLifecycle{}, err
	}

	return lifecycle, nil
}

func (l *hostLifecycle) observeRecord(
	record evidence.Record,
) error {
	message, ok := record.String("msg")
	if !ok {
		return nil
	}

	switch message {
	case "host.failed",
		"host.stopped",
		"host.shutdown.requested",
		"runtime.initialization.failed",
		"runtime.shutdown.step.failed",
		"runtime.shutdown.failed",
		"runtime.telemetry.shutdown.failed":
		return errInvalidHostLifecycle

	case "host.started",
		"host.waiting",
		"vm.connected",
		"vm.rejected",
		"runtime.started",
		"runtime.stopped",
		"runtime.cleanup.completed":
		return l.observeLifecycleEvent(message, record)

	default:
		// Unrelated evidence does not establish a lifecycle transition.
		return nil
	}
}

func (l *hostLifecycle) observeLifecycleEvent(
	message string,
	record evidence.Record,
) error {
	service, ok := record.String("service.name")
	if !ok || service != "hyperv-connect" {
		return errInvalidHostLifecycle
	}

	instance, ok := record.String("service.instance.id")
	if !ok || strings.TrimSpace(instance) == "" {
		return errInvalidHostLifecycle
	}

	if message == "host.started" {
		if l.phase != hostLifecycleEmpty {
			return errInvalidHostLifecycle
		}

		l.instanceID = instance
		l.phase = hostLifecycleStarted

		return nil
	}

	if l.phase == hostLifecycleEmpty || instance != l.instanceID {
		return errInvalidHostLifecycle
	}

	switch message {
	case "host.waiting":
		return l.observeWaiting()

	case "vm.connected":
		return l.observeConnection(record)

	case "vm.rejected":
		return l.observeRejection(record)

	default:
		return l.observeRuntimeEvent(message, record)
	}
}

func (l *hostLifecycle) observeWaiting() error {
	switch l.phase {
	case hostLifecycleStarted, hostLifecycleInitialRejected:
		l.phase = hostLifecycleWaiting

	case hostLifecycleRuntimeCleaned, hostLifecycleRecoveryRejected:
		l.phase = hostLifecycleRewaiting

	default:
		return errInvalidHostLifecycle
	}

	return nil
}

// observeRejection recognizes an explicitly rejected transport
// admission without establishing a connection or consuming a runtime ID.
//
// The producer must publish a renewed host.waiting event before
// another admission attempt can establish a connection.
func (l *hostLifecycle) observeRejection(
	record evidence.Record,
) error {
	level, _ := record.String("level")
	reason, _ := record.String("reason")

	if level != "WARN" {
		return errInvalidHostLifecycle
	}

	switch reason {
	case "unauthorized", "invalid_transport_address":
	default:
		return errInvalidHostLifecycle
	}

	switch l.phase {
	case hostLifecycleWaiting:
		l.phase = hostLifecycleInitialRejected

	case hostLifecycleRewaiting:
		l.phase = hostLifecycleRecoveryRejected

	default:
		return errInvalidHostLifecycle
	}

	return nil
}

func (l *hostLifecycle) observeConnection(
	record evidence.Record,
) error {
	runtimeID, ok := record.Uint64("runtime.id")
	if !ok || runtimeID == 0 {
		return errInvalidHostLifecycle
	}

	vmID, ok := record.String("vm.id")
	if !ok || strings.TrimSpace(vmID) == "" {
		return errInvalidHostLifecycle
	}

	switch l.phase {
	case hostLifecycleWaiting:
		if runtimeID != 1 {
			return errInvalidHostLifecycle
		}

		l.vmID = vmID
		l.runtimeID = runtimeID
		l.phase = hostLifecycleConnected

	case hostLifecycleRewaiting:
		if runtimeID != 2 || vmID != l.vmID {
			return errInvalidHostLifecycle
		}

		l.runtimeID = runtimeID
		l.phase = hostLifecycleReconnected

	default:
		return errInvalidHostLifecycle
	}

	return nil
}

func (l *hostLifecycle) observeRuntimeEvent(
	message string,
	record evidence.Record,
) error {
	runtimeID, ok := record.Uint64("runtime.id")
	if !ok || runtimeID == 0 || runtimeID != l.runtimeID {
		return errInvalidHostLifecycle
	}

	vmID, ok := record.String("vm.id")
	if !ok || vmID != l.vmID {
		return errInvalidHostLifecycle
	}

	switch message {
	case "runtime.started":
		switch l.phase {
		case hostLifecycleConnected:
			l.phase = hostLifecycleRuntimeReady
		case hostLifecycleReconnected:
			l.phase = hostLifecycleRecovered
		default:
			return errInvalidHostLifecycle
		}

	case "runtime.stopped":
		if l.phase != hostLifecycleRuntimeReady {
			return errInvalidHostLifecycle
		}

		active, ok := record.Uint64("active_handlers")
		if !ok || active != 0 {
			return errInvalidHostLifecycle
		}

		l.phase = hostLifecycleRuntimeStopped

	case "runtime.cleanup.completed":
		if l.phase != hostLifecycleRuntimeStopped {
			return errInvalidHostLifecycle
		}

		l.phase = hostLifecycleRuntimeCleaned

	default:
		return errInvalidHostLifecycle
	}

	return nil
}
