package host

import (
	"errors"
	"strings"
	"testing"
)

func TestEvaluateHostFlowReadinessInvalidOrder(t *testing.T) {
	lifecycle := validLifecycleRecords(t)
	flows := initialFlowRecords(t)

	tests := []struct {
		name      string
		lifecycle []string
		flow      string
	}{
		{
			"before runtime startup",
			lifecycle[:3],
			flows[0],
		},
		{
			"after runtime stop",
			lifecycle[:5],
			flows[0],
		},
		{
			"previous runtime after recovery",
			lifecycle,
			flows[0],
		},
		{
			"unexpected service name",
			lifecycle[:4],
			strings.Replace(
				flows[0],
				`"service.name":"hyperv-connect"`,
				`"service.name":"foreign-service"`,
				1,
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			records := append(
				append([]string{}, test.lifecycle...),
				test.flow,
			)

			result, err := evaluateHostFlowReadiness(
				lifecycleSnapshot(t, records),
				false,
			)

			if !errors.Is(err, errInvalidHostFlowEvidence) {
				t.Fatalf(
					"error = %v, want %v",
					err,
					errInvalidHostFlowEvidence,
				)
			}

			if result != (hostFlowReadiness{}) {
				t.Fatal("invalid flow returned partial readiness")
			}
		})
	}
}

func TestEvaluateHostFlowReadinessMaximumAdmissionRetries(t *testing.T) {
	lifecycle := validLifecycleRecords(t)
	flows := initialFlowRecords(t)

	records := append([]string{}, lifecycle[:4]...)
	records = append(records, flows[0])

	for range 7 {
		records = append(
			records,
			hostFlowRecord(
				t, 1, "flow.rejected", "tcp", "capacity", 0, 0,
			),
		)
	}

	records = append(records, flows[1:]...)

	result, err := evaluateHostFlowReadiness(
		lifecycleSnapshot(t, records),
		true,
	)
	if err != nil {
		t.Fatalf("flow readiness failed: %v", err)
	}

	if !result.initial {
		t.Fatal("allowed admission retries rejected")
	}
}
