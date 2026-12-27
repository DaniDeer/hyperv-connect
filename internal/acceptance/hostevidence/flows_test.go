package hostevidence

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"testing"
)

func TestEvaluateHostFlowsValid(t *testing.T) {
	t.Parallel()

	records := hostEvidenceTestLifecycleFixture()
	snapshot := hostEvidenceTestSnapshot(t, records...)

	if err := evaluateHostFlows(snapshot); err != nil {
		t.Fatalf("evaluateHostFlows() failed: %v", err)
	}
}

func TestEvaluateHostFlowsCumulativeUpperBound(t *testing.T) {
	t.Parallel()

	records := hostEvidenceTestLifecycleFixture()

	flowFixtureSetMetric(
		t, records, 1,
		"flow.completed", "tcp", "outcome", "success", 100,
	)

	flowFixtureSetMetric(
		t, records, 2,
		"flow.bytes", "udp", "direction", "outbound", math.MaxUint64,
	)

	snapshot := hostEvidenceTestSnapshot(t, records...)

	if err := evaluateHostFlows(snapshot); err != nil {
		t.Fatalf("evaluateHostFlows() failed: %v", err)
	}
}

func TestEvaluateHostFlowsInvalidEvents(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		runtimeID uint64
		message   string
		field     string
		match     string
		change    string
		value     string
		remove    bool
	}{
		{
			name:      "insufficient initial TCP success",
			runtimeID: 1,
			message:   "flow.closed",
			field:     "protocol",
			match:     "tcp",
			remove:    true,
		},
		{
			name:      "insufficient recovered TCP success",
			runtimeID: 2,
			message:   "flow.closed",
			field:     "protocol",
			match:     "tcp",
			remove:    true,
		},
		{
			name:      "missing TCP policy rejection",
			runtimeID: 1,
			message:   "flow.rejected",
			field:     "protocol",
			match:     "tcp",
			remove:    true,
		},
		{
			name:      "missing UDP policy rejection",
			runtimeID: 1,
			message:   "flow.rejected",
			field:     "protocol",
			match:     "udp",
			remove:    true,
		},
		{
			name:      "unexpected component",
			runtimeID: 1,
			message:   "flow.closed",
			field:     "protocol",
			match:     "tcp",
			change:    "component",
			value:     `"unknown"`,
		},
		{
			name:      "unexpected protocol",
			runtimeID: 1,
			message:   "flow.closed",
			field:     "protocol",
			match:     "tcp",
			change:    "protocol",
			value:     `"icmp"`,
		},
		{
			name:      "unexpected forwarding mode",
			runtimeID: 1,
			message:   "flow.closed",
			field:     "protocol",
			match:     "udp",
			change:    "mode",
			value:     `"unexpected"`,
		},
		{
			name:      "unexpected flow outcome",
			runtimeID: 1,
			message:   "flow.closed",
			field:     "protocol",
			match:     "udp",
			change:    "outcome",
			value:     `"error"`,
		},
		{
			name:      "insufficient idle datagrams",
			runtimeID: 1,
			message:   "flow.closed",
			field:     "protocol",
			match:     "udp",
			change:    "sent_datagrams",
			value:     "2",
		},
		{
			name:      "missing bidirectional UDP transfer",
			runtimeID: 2,
			message:   "flow.closed",
			field:     "protocol",
			match:     "udp",
			change:    "received_datagrams",
			value:     "0",
		},
		{
			name:      "invalid UDP transfer value",
			runtimeID: 2,
			message:   "flow.closed",
			field:     "protocol",
			match:     "udp",
			change:    "received_bytes",
			value:     `"120"`,
		},
		{
			name:      "missing UDP cancellation",
			runtimeID: 2,
			message:   "flow.closed",
			field:     "protocol",
			match:     "udp",
			change:    "outcome",
			value:     `"success"`,
		},
		{
			name:      "missing active UDP observation",
			runtimeID: 2,
			message:   "metrics.snapshot",
			field:     "trigger",
			match:     "periodic",
			remove:    true,
		},
		{
			name:      "missing shutdown metrics",
			runtimeID: 1,
			message:   "metrics.snapshot",
			field:     "trigger",
			match:     "shutdown",
			remove:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			records := hostEvidenceTestLifecycleFixture()

			index := flowFixtureIndex(
				t, records, tt.runtimeID,
				tt.message, tt.field, tt.match,
			)

			if tt.remove {
				records = slices.Delete(records, index, index+1)
			} else {
				flowFixtureSetField(
					t, records, index, tt.change, tt.value,
				)
			}

			assertHostFlowsRejected(t, records)
		})
	}
}

func TestEvaluateHostFlowsInvalidMetrics(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		runtimeID      uint64
		metric         string
		protocol       string
		dimension      string
		dimensionValue string
		value          uint64
	}{
		{
			"initial TCP completion",
			1, "flow.completed", "tcp", "outcome", "success", 1,
		},
		{
			"recovered TCP completion",
			2, "flow.completed", "tcp", "outcome", "success", 1,
		},
		{
			"UDP outbound datagrams",
			1, "flow.datagrams", "udp", "direction", "outbound", 2,
		},
		{
			"UDP inbound datagrams",
			1, "flow.datagrams", "udp", "direction", "inbound", 2,
		},
		{
			"UDP outbound bytes",
			1, "flow.bytes", "udp", "direction", "outbound", 1,
		},
		{
			"UDP inbound bytes",
			1, "flow.bytes", "udp", "direction", "inbound", 1,
		},
		{
			"remaining TCP flow",
			1, "flow.active", "tcp", "", "", 1,
		},
		{
			"remaining UDP flow",
			2, "flow.active", "udp", "", "", 1,
		},
		{
			"TCP policy rejection counter",
			1, "flow.rejections", "tcp", "reason", "policy", 0,
		},
		{
			"UDP policy rejection counter",
			1, "flow.rejections", "udp", "reason", "policy", 0,
		},
		{
			"UDP idle completion counter",
			1, "flow.completed", "udp", "outcome", "idle_timeout", 0,
		},
		{
			"UDP cancellation counter",
			2, "flow.completed", "udp", "outcome", "cancelled", 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			records := hostEvidenceTestLifecycleFixture()

			flowFixtureSetMetric(
				t,
				records,
				tt.runtimeID,
				tt.metric,
				tt.protocol,
				tt.dimension,
				tt.dimensionValue,
				tt.value,
			)

			assertHostFlowsRejected(t, records)
		})
	}
}

func TestEvaluateHostFlowsInvalidOrdering(t *testing.T) {
	t.Parallel()

	t.Run("flow before transport establishment", func(t *testing.T) {
		records := hostEvidenceTestLifecycleFixture()

		flow := flowFixtureIndex(
			t, records, 1, "flow.closed", "protocol", "tcp",
		)
		transport := flowFixtureIndex(
			t, records, 1, "runtime.transport.established", "", "",
		)

		records[flow], records[transport] =
			records[transport], records[flow]

		assertHostFlowsRejected(t, records)
	})

	t.Run("flow after final snapshot", func(t *testing.T) {
		records := hostEvidenceTestLifecycleFixture()

		flow := flowFixtureIndex(
			t, records, 1, "flow.closed", "protocol", "tcp",
		)
		final := flowFixtureIndex(
			t, records, 1, "metrics.snapshot", "trigger", "shutdown",
		)

		records[flow], records[final] = records[final], records[flow]

		assertHostFlowsRejected(t, records)
	})

	t.Run("UDP cancellation before shutdown request", func(t *testing.T) {
		records := hostEvidenceTestLifecycleFixture()

		cancelled := flowFixtureIndex(
			t, records, 2, "flow.closed", "protocol", "udp",
		)
		shutdown := flowFixtureIndex(
			t, records, 0, "host.shutdown.requested", "", "",
		)

		records[cancelled], records[shutdown] =
			records[shutdown], records[cancelled]

		assertHostFlowsRejected(t, records)
	})

	t.Run("active UDP observed only after shutdown request", func(t *testing.T) {
		records := hostEvidenceTestLifecycleFixture()

		periodic := flowFixtureIndex(
			t, records, 2, "metrics.snapshot", "trigger", "periodic",
		)
		shutdown := flowFixtureIndex(
			t, records, 0, "host.shutdown.requested", "", "",
		)

		records[periodic], records[shutdown] =
			records[shutdown], records[periodic]

		assertHostFlowsRejected(t, records)
	})

	t.Run("duplicate shutdown snapshot", func(t *testing.T) {
		records := hostEvidenceTestLifecycleFixture()

		final := flowFixtureIndex(
			t, records, 1, "metrics.snapshot", "trigger", "shutdown",
		)

		records = slices.Insert(records, final, records[final])

		assertHostFlowsRejected(t, records)
	})
}

func TestEvaluateHostFlowsCounterOverflow(t *testing.T) {
	t.Parallel()

	records := hostEvidenceTestLifecycleFixture()

	index := flowFixtureIndex(
		t, records, 1, "flow.closed", "protocol", "udp",
	)

	flowFixtureSetField(
		t, records, index, "sent_bytes",
		strconv.FormatUint(math.MaxUint64, 10),
	)

	records = slices.Insert(records, index, records[index])

	flowFixtureSetMetric(
		t, records, 1,
		"flow.bytes", "udp", "direction", "outbound", math.MaxUint64,
	)

	assertHostFlowsRejected(t, records)
}

func assertHostFlowsRejected(t *testing.T, records []string) {
	t.Helper()

	snapshot := hostEvidenceTestSnapshot(t, records...)

	if err := evaluateHostFlows(snapshot); !errors.Is(
		err, errInvalidHostFlowEvidence,
	) {
		t.Fatalf("evaluateHostFlows() error = %v, want %v",
			err, errInvalidHostFlowEvidence)
	}
}

func flowFixtureIndex(
	t *testing.T,
	records []string,
	runtimeID uint64,
	message string,
	field string,
	match string,
) int {
	t.Helper()

	for i, raw := range records {
		record := flowFixtureObject(t, []byte(raw))

		if string(record["msg"]) != strconv.Quote(message) {
			continue
		}

		if runtimeID == 0 {
			if _, exists := record["runtime.id"]; exists {
				continue
			}
		} else if string(record["runtime.id"]) !=
			strconv.FormatUint(runtimeID, 10) {
			continue
		}

		if field != "" &&
			string(record[field]) != strconv.Quote(match) {
			continue
		}

		return i
	}

	t.Fatalf(
		"fixture event missing: runtime=%d message=%s field=%s value=%s",
		runtimeID, message, field, match,
	)

	return -1
}

func flowFixtureSetField(
	t *testing.T,
	records []string,
	index int,
	field string,
	value string,
) {
	t.Helper()

	record := flowFixtureObject(t, []byte(records[index]))

	if _, exists := record[field]; !exists {
		t.Fatalf("fixture field missing: %s", field)
	}

	record[field] = json.RawMessage(value)
	records[index] = string(flowFixtureMarshal(t, record))
}

func flowFixtureSetMetric(
	t *testing.T,
	records []string,
	runtimeID uint64,
	metric string,
	protocol string,
	dimension string,
	dimensionValue string,
	value uint64,
) {
	t.Helper()

	index := flowFixtureIndex(
		t, records, runtimeID,
		"metrics.snapshot", "trigger", "shutdown",
	)

	record := flowFixtureObject(t, []byte(records[index]))
	snapshot := flowFixtureObject(t, record["snapshot"])

	var points []map[string]json.RawMessage
	if err := json.Unmarshal(snapshot["metrics"], &points); err != nil {
		t.Fatalf("decode fixture metric points: %v", err)
	}

	matches := 0

	for _, point := range points {
		if string(point["name"]) !=
			strconv.Quote("hyperv_connect."+metric) {
			continue
		}

		attrs := flowFixtureObject(t, point["attributes"])

		if string(attrs["protocol"]) != strconv.Quote(protocol) {
			continue
		}

		if dimension != "" &&
			string(attrs[dimension]) != strconv.Quote(dimensionValue) {
			continue
		}

		point["value"] = json.RawMessage(
			strconv.FormatUint(value, 10),
		)

		matches++
	}

	if matches != 1 {
		t.Fatalf(
			"fixture metric matches = %d, want 1: %s/%s/%s",
			matches, metric, protocol, dimensionValue,
		)
	}

	snapshot["metrics"] = flowFixtureMarshal(t, points)
	record["snapshot"] = flowFixtureMarshal(t, snapshot)
	records[index] = string(flowFixtureMarshal(t, record))
}

func flowFixtureObject(
	t *testing.T,
	raw []byte,
) map[string]json.RawMessage {
	t.Helper()

	var object map[string]json.RawMessage

	if err := json.Unmarshal(raw, &object); err != nil {
		t.Fatalf("decode fixture object: %v", err)
	}

	if object == nil {
		t.Fatal("fixture object is null")
	}

	return object
}

func flowFixtureMarshal(t *testing.T, value any) []byte {
	t.Helper()

	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode fixture object: %v", err)
	}

	return data
}
