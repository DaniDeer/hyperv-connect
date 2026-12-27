package hostevidence

import (
	"math"
	"slices"
	"strconv"
	"testing"
)

func TestEvaluateHostFlowsMaximumTransfer(t *testing.T) {
	t.Parallel()

	records := hostEvidenceTestLifecycleFixture()

	index := flowFixtureIndex(
		t, records, 1, "flow.closed", "protocol", "udp",
	)

	flowFixtureSetField(
		t, records, index, "sent_bytes",
		strconv.FormatUint(math.MaxUint64, 10),
	)

	flowFixtureSetMetric(
		t, records, 1,
		"flow.bytes", "udp", "direction", "outbound", math.MaxUint64,
	)

	snapshot := hostEvidenceTestSnapshot(t, records...)

	if err := evaluateHostFlows(snapshot); err != nil {
		t.Fatalf("maximum exact transfer rejected: %v", err)
	}
}

func TestEvaluateHostFlowsPeriodicMetrics(t *testing.T) {
	t.Parallel()

	t.Run("unrelated periodic metric", func(t *testing.T) {
		records := hostEvidenceTestLifecycleFixture()

		index := flowFixtureIndex(
			t, records, 2, "metrics.snapshot", "trigger", "periodic",
		)

		event := hostEvidenceTestMetricEvent(
			2,
			"periodic",
			hostEvidenceTestMetric(
				"flow.active", "tcp", 0, "", "", false,
			),
		)

		records = slices.Insert(records, index, event)

		snapshot := hostEvidenceTestSnapshot(t, records...)

		if err := evaluateHostFlows(snapshot); err != nil {
			t.Fatalf("optional UDP metric absence rejected: %v", err)
		}
	})

	t.Run("ambiguous periodic metric", func(t *testing.T) {
		records := hostEvidenceTestLifecycleFixture()

		index := flowFixtureIndex(
			t, records, 2, "metrics.snapshot", "trigger", "periodic",
		)

		point := hostEvidenceTestMetric(
			"flow.active", "udp", 1, "", "", false,
		)

		event := hostEvidenceTestMetricEvent(
			2, "periodic", point, point,
		)

		records = slices.Insert(records, index, event)

		assertHostFlowsRejected(t, records)
	})

	t.Run("zero active UDP flows", func(t *testing.T) {
		records := hostEvidenceTestLifecycleFixture()

		index := flowFixtureIndex(
			t, records, 2, "metrics.snapshot", "trigger", "periodic",
		)

		records[index] = hostEvidenceTestMetricEvent(
			2,
			"periodic",
			hostEvidenceTestMetric(
				"flow.active", "udp", 0, "", "", false,
			),
		)

		assertHostFlowsRejected(t, records)
	})

	t.Run("invalid periodic snapshot", func(t *testing.T) {
		records := hostEvidenceTestLifecycleFixture()

		index := flowFixtureIndex(
			t, records, 2, "metrics.snapshot", "trigger", "periodic",
		)

		flowFixtureSetField(t, records, index, "snapshot", `{}`)

		assertHostFlowsRejected(t, records)
	})
}

func TestEvaluateHostFlowsRuntimeBoundaries(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		runtimeID uint64
		message   string
		duplicate bool
	}{
		{
			name:      "missing initial transport",
			runtimeID: 1,
			message:   "runtime.transport.established",
		},
		{
			name:      "missing recovered connection",
			runtimeID: 2,
			message:   "vm.connected",
		},
		{
			name:      "duplicate runtime connection",
			runtimeID: 1,
			message:   "vm.connected",
			duplicate: true,
		},
		{
			name:      "duplicate transport establishment",
			runtimeID: 2,
			message:   "runtime.transport.established",
			duplicate: true,
		},
		{
			name:    "missing host shutdown request",
			message: "host.shutdown.requested",
		},
		{
			name:      "duplicate host shutdown request",
			message:   "host.shutdown.requested",
			duplicate: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			records := hostEvidenceTestLifecycleFixture()

			index := flowFixtureIndex(
				t, records, tt.runtimeID, tt.message, "", "",
			)

			if tt.duplicate {
				records = slices.Insert(records, index, records[index])
			} else {
				records = slices.Delete(records, index, index+1)
			}

			assertHostFlowsRejected(t, records)
		})
	}
}
