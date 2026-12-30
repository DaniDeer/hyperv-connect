package host

import (
	"encoding/json"
	"errors"
	"testing"
)

func hostAdmissionRetryRejection(
	t *testing.T,
	instance string,
	reason string,
) string {
	t.Helper()

	record, err := json.Marshal(map[string]string{
		"level":               "WARN",
		"msg":                 "vm.rejected",
		"service.name":        "hyperv-connect",
		"service.instance.id": instance,
		"reason":              reason,
	})
	if err != nil {
		t.Fatal(err)
	}

	return string(record)
}

func TestHostAdmissionRetryInitial(t *testing.T) {
	valid := validLifecycleRecords(t)

	records := append([]string{}, valid[:2]...)

	for _, reason := range []string{
		"unauthorized",
		"invalid_transport_address",
	} {
		records = append(
			records,
			hostAdmissionRetryRejection(
				t, lifecycleInstance, reason,
			),
			valid[1],
		)
	}

	records = append(records, valid[2:4]...)

	result, err := evaluateHostLifecycle(
		lifecycleSnapshot(t, records),
	)

	if err != nil ||
		result.phase != hostLifecycleRuntimeReady ||
		result.runtimeID != 1 ||
		result.vmID != lifecycleVM {
		t.Fatalf("initial admission retry failed: %+v %v", result, err)
	}
}

func TestHostAdmissionRetryRecovery(t *testing.T) {
	valid := validLifecycleRecords(t)

	records := append([]string{}, valid[:4]...)
	records = append(records, initialFlowRecords(t)...)
	records = append(records, valid[4:7]...)

	// Reproduce the actual producer sequence:
	// runtime.stopped, runtime.cleanup.completed,
	// host.waiting, vm.rejected, host.waiting.
	records = append(
		records,
		hostAdmissionRetryRejection(
			t, lifecycleInstance, "unauthorized",
		),
		valid[6],
	)

	records = append(records, valid[7:]...)
	records = append(records, recoveredFlowRecords(t)...)

	result, err := evaluateHostFlowReadiness(
		lifecycleSnapshot(t, records),
		false,
	)

	if err != nil ||
		!result.initial ||
		!result.recovered ||
		result.lifecycle.phase != hostLifecycleRecovered ||
		result.lifecycle.runtimeID != 2 ||
		result.lifecycle.vmID != lifecycleVM {
		t.Fatalf("recovery admission retry failed: %+v %v", result, err)
	}
}

func TestHostAdmissionRetryPending(t *testing.T) {
	valid := validLifecycleRecords(t)

	rejected := hostAdmissionRetryRejection(
		t, lifecycleInstance, "unauthorized",
	)

	records := append([]string{}, valid[:2]...)
	records = append(records, rejected)

	result, err := evaluateHostLifecycle(
		lifecycleSnapshot(t, records),
	)
	if err != nil {
		t.Fatalf("incomplete admission retry rejected: %v", err)
	}

	if result.phase == hostLifecycleWaiting ||
		result.runtimeID != 0 ||
		result.vmID != "" {
		t.Fatalf("rejection established listener readiness: %+v", result)
	}
}

func TestHostAdmissionRetryIncompleteRecovery(t *testing.T) {
	valid := validLifecycleRecords(t)

	records := append([]string{}, valid[:4]...)
	records = append(records, initialFlowRecords(t)...)
	records = append(records, valid[4:7]...)

	records = append(
		records,
		hostAdmissionRetryRejection(
			t, lifecycleInstance, "unauthorized",
		),
		valid[6],
	)

	result, err := evaluateHostFlowReadiness(
		lifecycleSnapshot(t, records),
		false,
	)

	if err != nil ||
		!result.initial ||
		result.recovered ||
		result.lifecycle.runtimeID != 1 {
		t.Fatalf("incomplete recovery misclassified: %+v %v", result, err)
	}
}

func TestHostAdmissionRetryInvalidRejection(t *testing.T) {
	valid := validLifecycleRecords(t)

	rejected := hostAdmissionRetryRejection(
		t, lifecycleInstance, "unauthorized",
	)

	tests := []struct {
		name    string
		records []string
	}{
		{
			name: "foreign host instance",
			records: append(
				append([]string{}, valid[:2]...),
				hostAdmissionRetryRejection(
					t, "foreign-instance", "unauthorized",
				),
			),
		},
		{
			name: "unknown rejection reason",
			records: append(
				append([]string{}, valid[:2]...),
				hostAdmissionRetryRejection(
					t, lifecycleInstance, "unknown",
				),
			),
		},
		{
			name: "rejection before waiting",
			records: []string{
				valid[0], rejected,
			},
		},
		{
			name: "rejection during active runtime",
			records: append(
				append([]string{}, valid[:4]...),
				rejected,
			),
		},
		{
			name: "connection without renewed waiting",
			records: []string{
				valid[0], valid[1], rejected, valid[2],
			},
		},
		{
			name: "repeated rejection without renewed waiting",
			records: []string{
				valid[0], valid[1], rejected, rejected,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := evaluateHostLifecycle(
				lifecycleSnapshot(t, test.records),
			)

			if result != (hostLifecycle{}) ||
				!errors.Is(err, errInvalidHostLifecycle) {
				t.Fatalf("invalid rejection accepted: %+v %v", result, err)
			}
		})
	}
}

func TestHostAdmissionRetryUnpairedWaiting(t *testing.T) {
	valid := validLifecycleRecords(t)

	for _, end := range []int{2, 7} {
		records := append([]string{}, valid[:end]...)
		records = append(records, valid[end-1])

		result, err := evaluateHostLifecycle(
			lifecycleSnapshot(t, records),
		)

		if result != (hostLifecycle{}) ||
			!errors.Is(err, errInvalidHostLifecycle) {
			t.Fatalf("unpaired waiting accepted: %+v %v", result, err)
		}
	}
}
