package host

import "github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"

// verifyFinalHostCapacity qualifies the retained capacity baseline,
// saturation, readmission, and recovery observations.
//
// It supplements the independent verification of completed host
// evidence. Historical observations do not require live freshness.
//
// The supplied snapshot must be the same observation used by
// the final host evidence verifier.
func verifyFinalHostCapacity(
	snapshot evidence.Snapshot,
	baseline hostCapacityBaseline,
) error {
	if !baseline.valid(baseline.timestamp) {
		return errInvalidHostCapacityEvidence
	}

	observation := finalHostCapacityObservation{
		progress: hostCapacityProgress{
			baseline: baseline,
		},
	}

	if err := snapshot.VisitRecords(observation.observe); err != nil {
		return err
	}

	if !observation.complete() {
		return errInvalidHostCapacityEvidence
	}

	return nil
}

// finalHostCapacityObservation reuses the initial runtime lifecycle
// and capacity progression without interpreting the completed second
// runtime as a live host readiness observation.
//
// Complete second-runtime lifecycle, shutdown, and flow verification
// remain the responsibility of the final host evidence verifier.
type finalHostCapacityObservation struct {
	lifecycle hostLifecycle
	progress  hostCapacityProgress
}

func (o *finalHostCapacityObservation) observe(
	record evidence.Record,
) error {
	// The first runtime must not produce additional observations
	// after the recovered runtime has been established.
	if o.lifecycle.phase == hostLifecycleRecovered {
		runtimeID, ok := record.Uint64("runtime.id")
		if ok && runtimeID == o.progress.baseline.runtimeID {
			return errInvalidHostCapacityEvidence
		}

		return nil
	}

	if err := o.lifecycle.observeRecord(record); err != nil {
		return err
	}

	message, _ := record.String("msg")

	switch message {
	case "metrics.snapshot", "flow.closed", "flow.rejected":
		if o.lifecycle.phase != hostLifecycleRuntimeReady {
			return errInvalidHostCapacityEvidence
		}

		observation, err := readHostCapacityObservation(
			record,
			o.lifecycle,
		)
		if err != nil {
			return err
		}

		return o.progress.observe(observation)

	default:
		return nil
	}
}

func (o *finalHostCapacityObservation) complete() bool {
	baseline := o.progress.baseline

	return o.lifecycle.phase == hostLifecycleRecovered &&
		o.lifecycle.runtimeID == 2 &&
		o.lifecycle.instanceID == baseline.instanceID &&
		o.lifecycle.vmID == baseline.vmID &&
		o.progress.baselineSeen &&
		o.progress.readmissionReady() &&
		o.progress.recoveryReady()
}
