package host

import (
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

type hostShutdownMetric struct {
	baseline  hostShutdownBaseline
	tcpActive uint64
	udpActive uint64
}

func (m hostShutdownMetric) inactive() bool {
	return m.tcpActive == 0 && m.udpActive == 0
}

func (m hostShutdownMetric) active() bool {
	return m.tcpActive == 1 && m.udpActive == 1
}

func (m hostShutdownMetric) fresh(now time.Time) bool {
	snapshot := hostMetricSnapshot{
		timestamp: m.baseline.timestamp,
	}

	return snapshot.fresh(now)
}

// visitHostShutdownMetrics observes periodic metrics in evidence order
// after the recovered runtime has been established.
func visitHostShutdownMetrics(
	snapshot evidence.Snapshot,
	visit func(hostShutdownMetric) error,
) error {
	var lifecycle hostLifecycle
	var previous time.Time

	return snapshot.VisitRecords(func(record evidence.Record) error {
		if err := lifecycle.observeRecord(record); err != nil {
			return err
		}

		message, _ := record.String("msg")

		if lifecycle.phase != hostLifecycleRecovered ||
			message != "metrics.snapshot" {
			return nil
		}

		metric, err := readHostMetricSnapshot(record)
		if err != nil {
			return err
		}

		if metric.instanceID != lifecycle.instanceID ||
			metric.vmID != lifecycle.vmID ||
			metric.runtimeID != lifecycle.runtimeID {
			return errInvalidShutdownEvidence
		}

		if metric.trigger != "periodic" {
			return nil
		}

		if !previous.IsZero() &&
			!metric.timestamp.After(previous) {
			return errInvalidShutdownEvidence
		}

		observation, err := readHostShutdownMetric(metric)
		if err != nil {
			return err
		}

		previous = metric.timestamp

		return visit(observation)
	})
}

func readHostShutdownMetric(
	snapshot hostMetricSnapshot,
) (hostShutdownMetric, error) {
	result := hostShutdownMetric{
		baseline: hostShutdownBaseline{
			instanceID: snapshot.instanceID,
			vmID:       snapshot.vmID,
			runtimeID:  snapshot.runtimeID,
			timestamp:  snapshot.timestamp.UTC(),
		},
	}

	counters := []struct {
		protocol string
		name     string
		target   *uint64
	}{
		{"tcp", "active", &result.tcpActive},
		{"udp", "active", &result.udpActive},
		{"tcp", "requests", &result.baseline.tcpRequests},
		{"udp", "requests", &result.baseline.udpRequests},
	}

	for _, counter := range counters {
		value, found, err := snapshot.flowCounter(
			counter.protocol,
			counter.name,
			"",
		)
		if err != nil {
			return hostShutdownMetric{}, err
		}

		if !found {
			return hostShutdownMetric{}, errInvalidShutdownEvidence
		}

		*counter.target = value
	}

	return result, nil
}
