package host

import (
	"strings"
	"testing"
	"time"
)

func TestEvaluateHostCapacityRetryBoundary(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	for _, retries := range []uint64{7, 8} {
		records := capacityTestTimeline()

		records[17] = capacityTestMetric(
			17,
			1,
			0,
			0,
			8+retries,
			7,
			1+retries,
			1,
		)

		// The original timeline already contains one retry.
		expanded := append([]string(nil), records[:15]...)

		for i := uint64(1); i < retries; i++ {
			expanded = append(expanded, records[14])
		}

		expanded = append(expanded, records[15:capacityTestReadmissionEnd]...)

		result, err := evaluateHostCapacity(
			capacityTestSnapshot(t, expanded),
			baseline,
			capacityTestTime(17),
		)

		if retries == 7 {
			if err != nil || !result.readmitted {
				t.Fatalf("valid retry boundary rejected: %+v, %v", result, err)
			}
		} else if err == nil && result.readmitted {
			t.Fatal("excessive retries accepted")
		}
	}
}

func TestEvaluateHostCapacityLateRejection(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	records := capacityTestTimeline()[:capacityTestReadmissionEnd]

	records[16] = capacityTestRejection(
		16, 1, "tcp", "capacity",
	)

	result, err := evaluateHostCapacity(
		capacityTestSnapshot(t, records),
		baseline,
		capacityTestTime(17),
	)

	if err == nil || result != (hostCapacityReadiness{}) {
		t.Fatal("TCP capacity rejection after successful readmission accepted")
	}
}

func TestEvaluateHostCapacityRecoveryFreshness(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	for _, delay := range []int{14, 15} {
		records := capacityTestTimeline()

		// Move the entire recovery sequence while preserving event order.
		for i := 19; i < len(records); i++ {
			records[i] = strings.Replace(
				records[i],
				capacityTestTime(i).Format(time.RFC3339Nano),
				capacityTestTime(i+delay).Format(time.RFC3339Nano),
				1,
			)
		}

		result, err := evaluateHostCapacity(
			capacityTestSnapshot(t, records),
			baseline,
			capacityTestTime(28+delay),
		)

		if err != nil {
			t.Fatal(err)
		}

		if result.recovered != (delay == 14) {
			t.Fatalf("unexpected recovery freshness result: %+v", result)
		}
	}
}
