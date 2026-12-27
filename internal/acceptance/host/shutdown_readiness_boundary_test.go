package host

import (
	"strings"
	"testing"
	"time"
)

func TestHostShutdownActiveCounterUpperBound(t *testing.T) {
	inactive := shutdownTestMetric(
		29,
		0,
		0,
		maxHostFlowCounter-1,
		maxHostFlowCounter-1,
	)

	baseline, ready, err := findHostShutdownBaseline(
		capacityTestSnapshot(t, shutdownTestRecords(inactive)),
		capacityTestTime(30),
	)
	if err != nil || !ready {
		t.Fatalf("upper boundary baseline: %t, %v", ready, err)
	}

	active, ready, err := evaluateHostShutdownActive(
		capacityTestSnapshot(t, shutdownTestRecords(
			inactive,
			shutdownTestMetric(
				31,
				1,
				1,
				maxHostFlowCounter,
				maxHostFlowCounter,
			),
		)),
		baseline,
		capacityTestTime(30),
		capacityTestTime(32),
	)
	if err != nil || !ready {
		t.Fatalf("upper boundary active observation: %t, %v", ready, err)
	}

	if active.baseline != baseline {
		t.Fatal("upper boundary baseline changed")
	}
}

func TestHostShutdownActiveCounterRollback(t *testing.T) {
	baseline := shutdownTestBaseline(t)

	got, ready, err := evaluateHostShutdownActive(
		capacityTestSnapshot(t, shutdownTestRecords(
			shutdownTestMetric(29, 0, 0, 5, 3),
			shutdownTestMetric(30, 1, 1, 6, 4),
			shutdownTestMetric(31, 0, 1, 5, 4),
			shutdownTestMetric(32, 1, 1, 6, 4),
		)),
		baseline,
		capacityTestTime(30),
		capacityTestTime(33),
	)

	if err == nil || ready || got != (hostShutdownActive{}) {
		t.Fatalf("counter rollback accepted: %+v, %t, %v", got, ready, err)
	}
}

func TestHostShutdownBaselineReversedTimestamps(t *testing.T) {
	got, ready, err := findHostShutdownBaseline(
		capacityTestSnapshot(t, shutdownTestRecords(
			shutdownTestMetric(30, 0, 0, 5, 3),
			shutdownTestMetric(29, 0, 0, 5, 3),
		)),
		capacityTestTime(31),
	)

	if err == nil || ready || got != (hostShutdownBaseline{}) {
		t.Fatalf("reversed timestamps accepted: %+v, %t, %v", got, ready, err)
	}
}

func TestHostShutdownBaselineDuplicateMetricPoint(t *testing.T) {
	record := shutdownTestMetric(29, 0, 0, 5, 3)

	duplicate := strings.Replace(
		record,
		`"value":5}`,
		`"value":5},{"name":"hyperv_connect.flow.requests","attributes":{"protocol":"tcp"},"value":5}`,
		1,
	)

	if duplicate == record {
		t.Fatal("duplicate metric fixture was not modified")
	}

	got, ready, err := findHostShutdownBaseline(
		capacityTestSnapshot(t, shutdownTestRecords(duplicate)),
		capacityTestTime(30),
	)

	if err == nil || ready || got != (hostShutdownBaseline{}) {
		t.Fatalf("duplicate metric accepted: %+v, %t, %v", got, ready, err)
	}
}

func TestHostShutdownBaselineMissingObservationTime(t *testing.T) {
	got, ready, err := findHostShutdownBaseline(
		capacityTestSnapshot(t, shutdownTestRecords(
			shutdownTestMetric(29, 0, 0, 5, 3),
		)),
		time.Time{},
	)

	if err == nil || ready || got != (hostShutdownBaseline{}) {
		t.Fatalf("missing observation time accepted: %+v, %t, %v", got, ready, err)
	}
}

func TestHostShutdownActiveInvalidObserver(t *testing.T) {
	var observer hostReadinessObserver

	got, err := observer.waitForShutdownActive(
		t.Context(),
		shutdownTestBaseline(t),
		capacityTestTime(30),
	)

	if err == nil || got != (hostShutdownActive{}) {
		t.Fatalf("invalid observer accepted: %+v, %v", got, err)
	}
}
