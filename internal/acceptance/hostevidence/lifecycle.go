package hostevidence

import (
	"errors"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

var errInvalidHostLifecycle = errors.New(
	"host evidence: invalid completed host lifecycle",
)

// hostLifecycleEvidence represents the successfully verified completed
// host lifecycle and its sequential runtime instances.
type hostLifecycleEvidence struct {
	identity     hostEvidenceIdentity
	runtimeCount uint64
}

type hostLifecycleState struct {
	started           bool
	shutdownRequested bool
	stopped           bool
	runtimeCount      uint64
	current           *runtimeLifecycleState
}

// evaluateHostLifecycle verifies the complete native host lifecycle,
// including runtime startup, service ownership, recovery, and shutdown.
func evaluateHostLifecycle(
	snapshot evidence.Snapshot,
) (hostLifecycleEvidence, error) {
	var state hostLifecycleState

	identity, err := visitHostRecords(snapshot, state.observe)
	if err != nil {
		return hostLifecycleEvidence{}, err
	}

	if !state.started ||
		!state.shutdownRequested ||
		!state.stopped ||
		state.runtimeCount != 2 ||
		state.current != nil ||
		identity.vmID == "" {
		return hostLifecycleEvidence{}, errInvalidHostLifecycle
	}

	return hostLifecycleEvidence{
		identity:     identity,
		runtimeCount: state.runtimeCount,
	}, nil
}

func (s *hostLifecycleState) observe(record hostRecord) error {
	// No record may appear after the final host stop.
	if s.stopped {
		return errInvalidHostLifecycle
	}

	if record.runtimeID != 0 {
		return s.observeRuntime(record)
	}

	switch record.message {
	case "host.started":
		if s.started || !validHostConfiguration(record.record) {
			return errInvalidHostLifecycle
		}

		s.started = true

	case "host.shutdown.requested":
		if !s.started ||
			s.shutdownRequested ||
			s.current == nil ||
			s.current.id != 2 ||
			s.current.phase != runtimeTransportEstablished {
			return errInvalidHostLifecycle
		}

		s.shutdownRequested = true

	case "host.stopped":
		if !s.started ||
			!s.shutdownRequested ||
			s.current != nil ||
			s.runtimeCount != 2 {
			return errInvalidHostLifecycle
		}

		s.stopped = true
	}

	return nil
}

func (s *hostLifecycleState) observeRuntime(record hostRecord) error {
	if record.message == "vm.connected" {
		if !s.started ||
			s.shutdownRequested ||
			s.current != nil ||
			s.runtimeCount >= 2 ||
			record.runtimeID != s.runtimeCount+1 {
			return errInvalidHostLifecycle
		}

		s.runtimeCount++

		s.current = &runtimeLifecycleState{
			id:    record.runtimeID,
			phase: runtimeInitializing,
		}

		return nil
	}

	if s.current == nil ||
		record.runtimeID != s.current.id {
		return errInvalidHostLifecycle
	}

	if record.message == "runtime.cleanup.completed" {
		if s.current.phase != runtimeStopped {
			return errInvalidHostLifecycle
		}

		s.current = nil

		return nil
	}

	return s.current.observe(record, s.shutdownRequested)
}

func validHostConfiguration(record evidence.Record) bool {
	mode, _ := record.String("configuration.mode")
	forwarding, _ := record.String("forwarding.mode")
	authorized, authorizedOK := record.Uint64("authorized_vms")
	tcp, tcpOK := record.Bool("external_tcp.enabled")
	udp, udpOK := record.Bool("external_udp.enabled")

	return mode == "declarative" &&
		forwarding == "authorized external test" &&
		authorizedOK &&
		authorized == 1 &&
		tcpOK &&
		tcp &&
		udpOK &&
		udp
}
