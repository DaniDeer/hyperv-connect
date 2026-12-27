package host

import (
	"slices"
	"testing"
)

func TestVerifyFinalHostCapacityRuntimeBoundaries(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	tests := []struct {
		name   string
		index  int
		record string
	}{
		{
			"before initial runtime start",
			3,
			capacityTestMetric(2, 1, 0, 1, 5, 4, 0, 0),
		},
		{
			"after initial runtime stop",
			22,
			capacityTestMetric(21, 1, 1, 1, 10, 8, 2, 1),
		},
		{
			"between runtime lifecycles",
			24,
			capacityTestRejection(23, 1, "tcp", "capacity"),
		},
		{
			"before recovered runtime start",
			25,
			capacityTestMetric(24, 2, 1, 1, 7, 6, 1, 1),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			records := slices.Insert(
				finalCapacityTestTimeline(),
				test.index,
				test.record,
			)

			snapshot := finalCapacityTestSnapshot(t, records)

			if err := verifyFinalHostCapacity(
				snapshot,
				baseline,
			); err == nil {
				t.Fatal("capacity observation outside runtime accepted")
			}
		})
	}
}

func TestVerifyFinalHostCapacityRecoveredRuntimeIsolation(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	records := slices.Insert(
		finalCapacityTestTimeline(),
		29,
		capacityTestRejection(29, 2, "tcp", "capacity"),
		capacityTestMetric(29, 2, 1, 1, 7, 6, 1, 1),
	)

	snapshot := finalCapacityTestSnapshot(t, records)

	if err := verifyFinalHostCapacity(
		snapshot,
		baseline,
	); err != nil {
		t.Fatalf("recovered runtime changed capacity qualification: %v", err)
	}
}

func TestVerifyFinalHostCapacityPrematureShutdown(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	records := slices.Insert(
		finalCapacityTestTimeline(),
		18,
		capacityTestEvent(17, 0, "host.shutdown.requested", ""),
	)

	snapshot := finalCapacityTestSnapshot(t, records)

	if err := verifyFinalHostCapacity(
		snapshot,
		baseline,
	); err == nil {
		t.Fatal("premature shutdown accepted")
	}
}
