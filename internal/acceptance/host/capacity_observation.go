package host

import (
	"strings"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

type hostCapacityObservation struct {
	instanceID string
	vmID       string
	runtimeID  uint64
	timestamp  time.Time
	message    string
	protocol   string
	detail     string
	periodic   bool
	counters   hostCapacityCounters
}

// visitHostCapacityObservations validates lifecycle and runtime correlation
// before exposing individual capacity-relevant observations.
func visitHostCapacityObservations(
	snapshot evidence.Snapshot,
	visit func(hostCapacityObservation) error,
) (hostLifecycle, bool, error) {
	var lifecycle hostLifecycle
	var running bool

	err := snapshot.VisitRecords(func(record evidence.Record) error {
		if err := lifecycle.observeRecord(record); err != nil {
			return err
		}

		message, _ := record.String("msg")

		switch message {
		case "runtime.started":
			running = true
			return nil
		case "runtime.stopped":
			running = false
			return nil
		case "metrics.snapshot", "flow.closed", "flow.rejected":
			if !running {
				return errInvalidHostCapacityEvidence
			}

			observation, err := readHostCapacityObservation(record, lifecycle)
			if err != nil {
				return err
			}

			return visit(observation)
		default:
			return nil
		}
	})

	if err != nil {
		return hostLifecycle{}, false, err
	}

	return lifecycle, running, nil
}

func readHostCapacityObservation(
	record evidence.Record,
	lifecycle hostLifecycle,
) (hostCapacityObservation, error) {
	service, _ := record.String("service.name")
	instanceID, _ := record.String("service.instance.id")
	vmID, _ := record.String("vm.id")
	runtimeID, ok := record.Uint64("runtime.id")

	if service != "hyperv-connect" ||
		instanceID != lifecycle.instanceID ||
		vmID != lifecycle.vmID ||
		!ok ||
		runtimeID == 0 ||
		runtimeID != lifecycle.runtimeID {
		return hostCapacityObservation{}, errInvalidHostCapacityEvidence
	}

	rawTimestamp, ok := record.String("time")
	if !ok {
		return hostCapacityObservation{}, errInvalidHostCapacityEvidence
	}

	timestamp, err := time.Parse(time.RFC3339Nano, rawTimestamp)
	if err != nil || timestamp.IsZero() {
		return hostCapacityObservation{}, errInvalidHostCapacityEvidence
	}

	message, _ := record.String("msg")

	observation := hostCapacityObservation{
		instanceID: instanceID,
		vmID:       vmID,
		runtimeID:  runtimeID,
		timestamp:  timestamp,
		message:    message,
	}

	if message == "metrics.snapshot" {
		metrics, err := readHostMetricSnapshot(record)
		if err != nil {
			return hostCapacityObservation{}, err
		}

		observation.periodic = metrics.trigger == "periodic"

		if observation.periodic {
			observation.counters, err = readHostCapacityCounters(metrics)
			if err != nil {
				return hostCapacityObservation{}, err
			}
		}

		return observation, nil
	}

	protocol, ok := record.String("protocol")
	if !ok || strings.TrimSpace(protocol) == "" {
		return hostCapacityObservation{}, errInvalidHostCapacityEvidence
	}

	field := "outcome"
	if message == "flow.rejected" {
		field = "reason"
	}

	detail, ok := record.String(field)
	if !ok || strings.TrimSpace(detail) == "" {
		return hostCapacityObservation{}, errInvalidHostCapacityEvidence
	}

	observation.protocol = protocol
	observation.detail = detail

	return observation, nil
}

// readHostCapacityCounters retains the existing capacity semantics
// in which absent metric points represent zero, while malformed
// or ambiguous points remain errors.
func readHostCapacityCounters(
	snapshot hostMetricSnapshot,
) (hostCapacityCounters, error) {
	var counters hostCapacityCounters

	fields := []struct {
		protocol string
		name     string
		reason   string
		target   *uint64
	}{
		{"tcp", "active", "", &counters.tcpActive},
		{"udp", "active", "", &counters.udpActive},
		{"tcp", "requests", "", &counters.tcpRequests},
		{"udp", "requests", "", &counters.udpRequests},
		{"tcp", "rejections", "capacity", &counters.tcpRejected},
		{"udp", "rejections", "capacity", &counters.udpRejected},
	}

	for _, field := range fields {
		value, _, err := snapshot.flowCounter(
			field.protocol,
			field.name,
			field.reason,
		)
		if err != nil {
			return hostCapacityCounters{}, err
		}

		*field.target = value
	}

	return counters, nil
}
