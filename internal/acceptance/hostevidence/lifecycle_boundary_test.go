package hostevidence

import "testing"

func TestEvaluateHostLifecycleAdditionalRecords(t *testing.T) {
	records := hostEvidenceTestLifecycleFixture()

	records = append(
		[]string{
			hostEvidenceTestRecord("additional.startup.event", "DEBUG", ""),
		},
		records...,
	)

	result, err := evaluateHostLifecycle(
		hostEvidenceTestSnapshot(t, records...),
	)

	if err != nil || result.runtimeCount != 2 {
		t.Fatalf("valid additional startup record rejected: %v", err)
	}
}

func TestEvaluateHostLifecycleThirdRuntime(t *testing.T) {
	records := hostEvidenceTestLifecycleFixture()

	records = append(
		records[:len(records)-1],
		hostEvidenceTestRuntimeRecord(3, "vm.connected", ""),
		hostEvidenceTestRecord("host.stopped", "INFO", ""),
	)

	assertHostLifecycleRejected(t, records)
}

func TestEvaluateHostLifecycleMetricAfterFinalSnapshot(t *testing.T) {
	records := hostEvidenceTestLifecycleFixture()

	index := hostLifecycleTestIndex(
		t, records, 1, "runtime.stopped", "",
	)

	prefix := append([]string(nil), records[:index]...)

	prefix = append(
		prefix,
		hostEvidenceTestMetricEvent(1, "periodic"),
	)

	assertHostLifecycleRejected(
		t,
		append(prefix, records[index:]...),
	)
}

func TestEvaluateHostLifecycleUnexpectedShutdownRequest(t *testing.T) {
	records := hostEvidenceTestLifecycleFixture()

	index := hostLifecycleTestIndex(
		t, records, 1, "runtime.transport.established", "",
	)

	prefix := append([]string(nil), records[:index+1]...)

	prefix = append(
		prefix,
		hostEvidenceTestRecord("host.shutdown.requested", "INFO", ""),
	)

	assertHostLifecycleRejected(
		t,
		append(prefix, records[index+1:]...),
	)
}
