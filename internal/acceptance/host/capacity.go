package host

import (
	"errors"
	"strings"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

var errInvalidHostCapacityEvidence = errors.New(
	"host evidence: invalid capacity evidence",
)

type hostCapacityCounters struct {
	tcpActive   uint64
	udpActive   uint64
	tcpRequests uint64
	udpRequests uint64
	tcpRejected uint64
	udpRejected uint64
}

// hostCapacityBaseline preserves the initial runtime identity and
// the observed counters before capacity qualification begins.
type hostCapacityBaseline struct {
	instanceID string
	vmID       string
	runtimeID  uint64
	timestamp  time.Time
	counters   hostCapacityCounters
}

// hostCapacityReadiness describes the qualified capacity milestones.
// Freshness is required for live saturation readiness, but not for
// historical evidence evaluated after recovery.
type hostCapacityReadiness struct {
	saturated       bool
	freshSaturation bool
	readmitted      bool
	recovered       bool
}

// findHostCapacityBaseline observes the latest eligible periodic
// snapshot of the initial runtime following UDP idle expiration.
func findHostCapacityBaseline(
	snapshot evidence.Snapshot,
	now time.Time,
) (hostCapacityBaseline, bool, error) {
	if now.IsZero() {
		return hostCapacityBaseline{}, false, errInvalidHostCapacityEvidence
	}

	var latest hostCapacityObservation
	var lastIdle time.Time

	lifecycle, running, err := visitHostCapacityObservations(
		snapshot,
		func(observation hostCapacityObservation) error {
			if observation.runtimeID != 1 {
				return nil
			}

			if observation.message == "flow.closed" &&
				observation.protocol == "udp" &&
				observation.detail == "idle_timeout" {
				lastIdle = observation.timestamp
			}

			if observation.periodic {
				latest = observation
			}

			return nil
		},
	)

	if err != nil {
		return hostCapacityBaseline{}, false, err
	}

	clock := hostMetricSnapshot{timestamp: latest.timestamp}

	if !running ||
		lifecycle.runtimeID != 1 ||
		lastIdle.IsZero() ||
		!latest.timestamp.After(lastIdle) ||
		!clock.fresh(now) ||
		latest.counters.tcpActive != 0 ||
		latest.counters.udpActive != 1 {
		return hostCapacityBaseline{}, false, nil
	}

	return hostCapacityBaseline{
		instanceID: latest.instanceID,
		vmID:       latest.vmID,
		runtimeID:  latest.runtimeID,
		timestamp:  latest.timestamp,
		counters:   latest.counters,
	}, true, nil
}

// evaluateHostCapacity qualifies saturation, readmission, and recovery
// relative to a previously acquired and still observable baseline.
func evaluateHostCapacity(
	snapshot evidence.Snapshot,
	baseline hostCapacityBaseline,
	now time.Time,
) (hostCapacityReadiness, error) {
	if !baseline.valid(now) {
		return hostCapacityReadiness{}, errInvalidHostCapacityEvidence
	}

	progress := hostCapacityProgress{baseline: baseline}

	lifecycle, running, err := visitHostCapacityObservations(
		snapshot,
		progress.observe,
	)
	if err != nil {
		return hostCapacityReadiness{}, err
	}

	if !progress.baselineSeen {
		return hostCapacityReadiness{}, errInvalidHostCapacityEvidence
	}

	clock := hostMetricSnapshot{timestamp: progress.saturationTime}

	result := hostCapacityReadiness{
		saturated:       !progress.saturationTime.IsZero(),
		freshSaturation: clock.fresh(now),
		readmitted:      progress.readmissionReady(),
	}

	if result.readmitted &&
		running &&
		lifecycle.runtimeID == 2 &&
		progress.recoveryReady() {
		flows, err := evaluateHostFlowReadiness(snapshot, true)
		if err != nil {
			return hostCapacityReadiness{}, err
		}

		result.recovered = flows.recovered
	}

	return result, nil
}

func (b hostCapacityBaseline) valid(now time.Time) bool {
	return b.runtimeID == 1 &&
		strings.TrimSpace(b.instanceID) != "" &&
		strings.TrimSpace(b.vmID) != "" &&
		!b.timestamp.IsZero() &&
		!now.IsZero() &&
		!b.timestamp.After(now) &&
		b.counters.tcpActive == 0 &&
		b.counters.udpActive == 1
}
