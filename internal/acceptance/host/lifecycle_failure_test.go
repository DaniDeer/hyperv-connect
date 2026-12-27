package host

import (
	"errors"
	"testing"
)

func TestEvaluateHostLifecyclePrematureShutdown(t *testing.T) {
	tests := []struct {
		message   string
		runtimeID uint64
		vmID      string
	}{
		{
			message: "host.shutdown.requested",
		},
		{
			message:   "runtime.shutdown.step.failed",
			runtimeID: 2,
			vmID:      lifecycleVM,
		},
		{
			message:   "runtime.shutdown.failed",
			runtimeID: 2,
			vmID:      lifecycleVM,
		},
		{
			message:   "runtime.telemetry.shutdown.failed",
			runtimeID: 2,
			vmID:      lifecycleVM,
		},
	}

	for _, test := range tests {
		t.Run(test.message, func(t *testing.T) {
			records := validLifecycleRecords(t)

			records = append(
				records,
				lifecycleRecord(
					t,
					test.message,
					test.runtimeID,
					test.vmID,
				),
			)

			result, err := evaluateHostLifecycle(
				lifecycleSnapshot(t, records),
			)

			if !errors.Is(err, errInvalidHostLifecycle) {
				t.Fatalf(
					"error = %v, want %v",
					err,
					errInvalidHostLifecycle,
				)
			}

			if result != (hostLifecycle{}) {
				t.Fatal("premature shutdown returned lifecycle state")
			}
		})
	}
}
