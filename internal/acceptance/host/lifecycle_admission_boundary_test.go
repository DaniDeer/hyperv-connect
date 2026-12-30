package host

import (
	"errors"
	"strings"
	"testing"
)

func TestHostAdmissionRetryBoundaryPendingRecovery(t *testing.T) {
	valid := validLifecycleRecords(t)

	records := append([]string{}, valid[:7]...)
	records = append(
		records,
		hostAdmissionRetryRejection(
			t, lifecycleInstance, "unauthorized",
		),
	)

	result, err := evaluateHostLifecycle(
		lifecycleSnapshot(t, records),
	)

	if err != nil ||
		result.phase != hostLifecycleRecoveryRejected ||
		result.instanceID != lifecycleInstance ||
		result.runtimeID != 1 ||
		result.vmID != lifecycleVM {
		t.Fatalf("pending recovery identity changed: %+v %v", result, err)
	}
}

func TestHostAdmissionRetryBoundaryMalformedRejection(t *testing.T) {
	valid := validLifecycleRecords(t)

	rejected := hostAdmissionRetryRejection(
		t, lifecycleInstance, "unauthorized",
	)

	for _, record := range []string{
		lifecycleRecord(t, "vm.rejected", 0, ""),
		hostAdmissionRetryRejection(
			t, lifecycleInstance, "",
		),
		strings.Replace(
			rejected, `"WARN"`, `"INFO"`, 1,
		),
		strings.Replace(
			rejected, `"hyperv-connect"`, `"foreign-service"`, 1,
		),
		strings.Replace(
			rejected, `"unauthorized"`, `42`, 1,
		),
	} {
		records := append([]string{}, valid[:2]...)
		records = append(records, record)

		result, err := evaluateHostLifecycle(
			lifecycleSnapshot(t, records),
		)

		if result != (hostLifecycle{}) ||
			!errors.Is(err, errInvalidHostLifecycle) {
			t.Fatalf("malformed rejection accepted: %+v %v", result, err)
		}
	}
}

func TestHostAdmissionRetryBoundaryForeignRecovery(t *testing.T) {
	valid := validLifecycleRecords(t)

	records := append([]string{}, valid[:7]...)
	records = append(
		records,
		hostAdmissionRetryRejection(
			t, lifecycleInstance, "unauthorized",
		),
		valid[6],
	)

	for _, connected := range []string{
		lifecycleRecord(t, "vm.connected", 2, "foreign-vm"),
		lifecycleRecord(t, "vm.connected", 1, lifecycleVM),
		lifecycleRecord(t, "vm.connected", 3, lifecycleVM),
	} {
		document := append([]string{}, records...)
		document = append(document, connected)

		result, err := evaluateHostLifecycle(
			lifecycleSnapshot(t, document),
		)

		if result != (hostLifecycle{}) ||
			!errors.Is(err, errInvalidHostLifecycle) {
			t.Fatalf("invalid recovered identity accepted: %+v %v", result, err)
		}
	}
}

func TestHostAdmissionRetryBoundaryUnrelatedEvidence(t *testing.T) {
	valid := validLifecycleRecords(t)

	records := []string{
		valid[0],
		valid[1],
		`{"msg":"unrelated.diagnostic"}`,
		valid[1],
	}

	result, err := evaluateHostLifecycle(
		lifecycleSnapshot(t, records),
	)

	if result != (hostLifecycle{}) ||
		!errors.Is(err, errInvalidHostLifecycle) {
		t.Fatalf("unrelated evidence authorized retry: %+v %v", result, err)
	}
}

func TestHostAdmissionRetryBoundaryMultipleRejections(t *testing.T) {
	valid := validLifecycleRecords(t)

	records := append([]string{}, valid[:7]...)

	for range 3 {
		records = append(
			records,
			hostAdmissionRetryRejection(
				t, lifecycleInstance, "unauthorized",
			),
			valid[6],
		)
	}

	records = append(records, valid[7:]...)

	result, err := evaluateHostLifecycle(
		lifecycleSnapshot(t, records),
	)

	if err != nil ||
		result.phase != hostLifecycleRecovered ||
		result.runtimeID != 2 ||
		result.vmID != lifecycleVM {
		t.Fatalf("retries changed runtime identity: %+v %v", result, err)
	}
}

func TestHostAdmissionRetryBoundaryCapacityRecovery(t *testing.T) {
	timeline := capacityTestTimeline()

	records := append([]string{}, timeline[:24]...)

	records = append(
		records,
		capacityTestEvent(
			23, 0, "vm.rejected",
			`,"level":"WARN","reason":"unauthorized"`,
		),
		timeline[23],
	)

	records = append(records, timeline[24:]...)

	result, err := evaluateHostCapacity(
		capacityTestSnapshot(t, records),
		capacityTestAcquireBaseline(t),
		capacityTestTime(28),
	)

	if err != nil || !result.recovered {
		t.Fatalf("capacity admission retry failed: %+v %v", result, err)
	}
}

func TestHostAdmissionRetryBoundaryFinalCapacity(t *testing.T) {
	timeline := finalCapacityTestTimeline()

	records := append([]string{}, timeline[:24]...)

	records = append(
		records,
		capacityTestEvent(
			23, 0, "vm.rejected",
			`,"level":"WARN","reason":"unauthorized"`,
		),
		timeline[23],
	)

	records = append(records, timeline[24:]...)

	if err := verifyFinalHostCapacity(
		finalCapacityTestSnapshot(t, records),
		capacityTestAcquireBaseline(t),
	); err != nil {
		t.Fatalf("final capacity admission retry failed: %v", err)
	}
}
