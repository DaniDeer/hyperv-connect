package host

import (
	"errors"
	"strings"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

const hostMetricFreshness = 15 * time.Second

const maxHostFlowCounter = 1<<63 - 1

var errInvalidHostMetricEvidence = errors.New(
	"host evidence: invalid metric snapshot",
)

// hostMetricSnapshot represents a correlated structured metric observation.
type hostMetricSnapshot struct {
	instanceID string
	vmID       string
	runtimeID  uint64
	timestamp  time.Time
	trigger    string
	metrics    []evidence.Record
}

// readHostMetricSnapshot validates the metric envelope and its identity.
func readHostMetricSnapshot(record evidence.Record) (hostMetricSnapshot, error) {
	message, _ := record.String("msg")
	service, _ := record.String("service.name")
	instanceID, _ := record.String("service.instance.id")
	vmID, _ := record.String("vm.id")
	runtimeID, runtimeOK := record.Uint64("runtime.id")
	trigger, _ := record.String("trigger")

	if message != "metrics.snapshot" ||
		service != "hyperv-connect" ||
		strings.TrimSpace(instanceID) == "" ||
		strings.TrimSpace(vmID) == "" ||
		!runtimeOK ||
		runtimeID == 0 ||
		strings.TrimSpace(trigger) == "" {
		return hostMetricSnapshot{}, errInvalidHostMetricEvidence
	}

	rawTimestamp, ok := record.String("time")
	if !ok {
		return hostMetricSnapshot{}, errInvalidHostMetricEvidence
	}

	timestamp, err := time.Parse(time.RFC3339Nano, rawTimestamp)
	if err != nil || timestamp.IsZero() {
		return hostMetricSnapshot{}, errInvalidHostMetricEvidence
	}

	snapshot, ok := record.Object("snapshot")
	if !ok {
		return hostMetricSnapshot{}, errInvalidHostMetricEvidence
	}

	metrics, ok := snapshot.Objects("metrics")
	if !ok {
		return hostMetricSnapshot{}, errInvalidHostMetricEvidence
	}

	return hostMetricSnapshot{
		instanceID: instanceID,
		vmID:       vmID,
		runtimeID:  runtimeID,
		timestamp:  timestamp,
		trigger:    trigger,
		metrics:    metrics,
	}, nil
}

// flowCounter distinguishes absent counters from explicit zero values.
// Duplicate or invalid matching metric points are errors.
func (s hostMetricSnapshot) flowCounter(
	protocol string,
	name string,
	reason string,
) (uint64, bool, error) {
	metricName := "hyperv_connect.flow." + name

	var result uint64
	var found bool

	for _, metric := range s.metrics {
		actualName, _ := metric.String("name")
		if actualName != metricName {
			continue
		}

		matches, err := matchesHostFlowMetric(
			metric,
			protocol,
			reason,
		)
		if err != nil {
			return 0, false, err
		}
		if !matches {
			continue
		}

		if found {
			return 0, false, errInvalidHostMetricEvidence
		}

		value, ok := metric.Uint64("value")
		if !ok || value > maxHostFlowCounter {
			return 0, false, errInvalidHostMetricEvidence
		}

		result = value
		found = true
	}

	return result, found, nil
}

func matchesHostFlowMetric(
	metric evidence.Record,
	protocol string,
	reason string,
) (bool, error) {
	attributes, ok := metric.Object("attributes")
	if !ok {
		return false, errInvalidHostMetricEvidence
	}

	actualProtocol, ok := attributes.String("protocol")
	if !ok || strings.TrimSpace(actualProtocol) == "" {
		return false, errInvalidHostMetricEvidence
	}

	if actualProtocol != protocol {
		return false, nil
	}

	if reason == "" {
		return true, nil
	}

	actualReason, ok := attributes.String("reason")
	if !ok || strings.TrimSpace(actualReason) == "" {
		return false, errInvalidHostMetricEvidence
	}

	return actualReason == reason, nil
}

// fresh reports whether the snapshot is at most fifteen seconds old
// and is not dated in the future.
func (s hostMetricSnapshot) fresh(now time.Time) bool {
	if s.timestamp.IsZero() || now.IsZero() {
		return false
	}

	age := now.Sub(s.timestamp)

	return age >= 0 && age <= hostMetricFreshness
}
