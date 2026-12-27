package hostevidence

import (
	"errors"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

var errInvalidHostFlowEvidence = errors.New(
	"host evidence: invalid runtime flow evidence",
)

// hostFlowVerification retains only the current runtime's flow
// observations and the host shutdown boundary.
type hostFlowVerification struct {
	runtime           runtimeFlowEvidence
	shutdownRequested bool
}

// evaluateHostFlows verifies the recorded flow observations against
// the cumulative runtime shutdown metrics.
func evaluateHostFlows(snapshot evidence.Snapshot) error {
	var verification hostFlowVerification

	_, err := visitHostRecords(snapshot, verification.observe)
	if err != nil {
		return err
	}

	if verification.runtime.id != 2 ||
		!verification.runtime.final ||
		!verification.shutdownRequested {
		return errInvalidHostFlowEvidence
	}

	return nil
}

func (v *hostFlowVerification) observe(record hostRecord) error {
	switch record.message {
	case "vm.connected":
		return v.beginRuntime(record.runtimeID)

	case "host.shutdown.requested":
		return v.observeShutdownRequest()
	}

	if record.runtimeID == 0 {
		return nil
	}

	if record.runtimeID != v.runtime.id {
		return errInvalidHostFlowEvidence
	}

	switch record.message {
	case "runtime.transport.established":
		if v.runtime.established || v.runtime.final {
			return errInvalidHostFlowEvidence
		}

		v.runtime.established = true

	case "flow.closed", "flow.rejected":
		return v.runtime.observeFlow(record, v.shutdownRequested)

	case "metrics.snapshot":
		return v.runtime.observeMetrics(record, v.shutdownRequested)
	}

	return nil
}

func (v *hostFlowVerification) beginRuntime(id uint64) error {
	if id == 0 || id > 2 ||
		id != v.runtime.id+1 ||
		v.shutdownRequested {
		return errInvalidHostFlowEvidence
	}

	if v.runtime.id != 0 && !v.runtime.final {
		return errInvalidHostFlowEvidence
	}

	v.runtime = runtimeFlowEvidence{id: id}

	return nil
}

func (v *hostFlowVerification) observeShutdownRequest() error {
	if v.shutdownRequested ||
		v.runtime.id != 2 ||
		!v.runtime.established ||
		v.runtime.final {
		return errInvalidHostFlowEvidence
	}

	v.shutdownRequested = true

	return nil
}

func (r *runtimeFlowEvidence) observeMetrics(
	record hostRecord,
	shutdownRequested bool,
) error {
	trigger, ok := record.record.String("trigger")
	if !ok || r.final {
		return errInvalidHostFlowEvidence
	}

	switch trigger {
	case "periodic":
		return r.observePeriodicMetrics(record, shutdownRequested)

	case "shutdown":
		if !r.established || (r.id == 2 && !shutdownRequested) {
			return errInvalidHostFlowEvidence
		}

		snapshot, err := readFinalMetricSnapshot(record.record)
		if err != nil {
			return errInvalidHostFlowEvidence
		}

		if err := r.reconcile(snapshot); err != nil {
			return err
		}

		r.final = true
	}

	return nil
}

func (r *runtimeFlowEvidence) observePeriodicMetrics(
	record hostRecord,
	shutdownRequested bool,
) error {
	if r.id != 2 || shutdownRequested {
		return nil
	}

	snapshot, err := readFinalMetricSnapshot(record.record)
	if err != nil {
		return errInvalidHostFlowEvidence
	}

	active, found, err := snapshot.findSum(
		"flow.active",
		"udp",
		"",
		"",
		false,
	)
	if err != nil {
		return errInvalidHostFlowEvidence
	}

	if r.established && found && active > 0 {
		r.periodicActiveUDP = true
	}

	return nil
}
