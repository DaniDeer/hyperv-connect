package host

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

func TestEvaluateHostFlowReadinessInitial(t *testing.T) {
	valid := initialFlowRecords(t)

	capacity := hostFlowRecord(
		t, 1, "flow.rejected", "tcp", "capacity", 0, 0,
	)

	retry := append([]string{valid[0], capacity}, valid[1:]...)

	excessiveRetries := []string{valid[0]}
	for range 8 {
		excessiveRetries = append(excessiveRetries, capacity)
	}
	excessiveRetries = append(excessiveRetries, valid[1:]...)

	tests := []struct {
		name     string
		flows    []string
		capacity bool
		want     bool
	}{
		{
			"standard",
			valid, false, true,
		},
		{
			"missing flows",
			nil, false, false,
		},
		{
			"one TCP completion",
			valid[1:], false, false,
		},
		{
			"missing UDP idle expiration",
			append(append([]string{}, valid[:2]...), valid[3:]...),
			false, false,
		},
		{
			"insufficient sent datagrams",
			replaceFlowRecord(
				valid, 2,
				hostFlowRecord(t, 1, "flow.closed", "udp", "idle_timeout", 2, 3),
			),
			false, false,
		},
		{
			"insufficient received datagrams",
			replaceFlowRecord(
				valid, 2,
				hostFlowRecord(t, 1, "flow.closed", "udp", "idle_timeout", 3, 2),
			),
			false, false,
		},
		{
			"duplicate policy rejection",
			append(append([]string{}, valid...), valid[3]),
			false, false,
		},
		{
			"missing UDP policy rejection",
			valid[:4], false, false,
		},
		{
			"standard capacity rejection",
			retry, false, false,
		},
		{
			"capacity baseline",
			valid, true, true,
		},
		{
			"capacity readmission retry",
			retry, true, true,
		},
		{
			"excessive admission retries",
			excessiveRetries, true, false,
		},
		{
			"late capacity rejection",
			append(append([]string{}, valid...), capacity),
			true, false,
		},
		{
			"extra standard TCP success",
			append(append([]string{}, valid...), valid[0]),
			false, true,
		},
		{
			"extra capacity TCP success",
			append(append([]string{}, valid...), valid[0]),
			true, false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			records := append(
				append([]string{}, validLifecycleRecords(t)[:4]...),
				test.flows...,
			)

			result, err := evaluateHostFlowReadiness(
				lifecycleSnapshot(t, records),
				test.capacity,
			)
			if err != nil {
				t.Fatalf("flow readiness failed: %v", err)
			}

			if result.initial != test.want || result.recovered {
				t.Fatalf(
					"initial = %t, recovered = %t, want initial = %t",
					result.initial,
					result.recovered,
					test.want,
				)
			}

			if result.lifecycle.phase != hostLifecycleRuntimeReady {
				t.Fatal("initial lifecycle state not preserved")
			}
		})
	}
}

func TestEvaluateHostFlowReadinessRecovered(t *testing.T) {
	valid := recoveredFlowRecords(t)

	capacity := hostFlowRecord(
		t, 2, "flow.rejected", "tcp", "capacity", 0, 0,
	)

	policy := hostFlowRecord(
		t, 2, "flow.rejected", "tcp", "policy", 0, 0,
	)

	retry := append([]string{valid[0], capacity}, valid[1:]...)

	tests := []struct {
		name     string
		flows    []string
		capacity bool
		want     bool
	}{
		{
			"standard recovery",
			valid, false, true,
		},
		{
			"previous runtime evidence is insufficient",
			nil, false, false,
		},
		{
			"missing recovered TCP completion",
			valid[1:], false, false,
		},
		{
			"missing recovered UDP expiration",
			valid[:2], false, false,
		},
		{
			"no received UDP datagrams",
			replaceFlowRecord(
				valid, 2,
				hostFlowRecord(t, 2, "flow.closed", "udp", "idle_timeout", 1, 0),
			),
			false, false,
		},
		{
			"standard capacity rejection",
			retry, false, false,
		},
		{
			"capacity recovery flow evidence",
			valid, true, true,
		},
		{
			"capacity recovery retry",
			retry, true, true,
		},
		{
			"capacity recovery TCP policy rejection",
			append(append([]string{}, valid...), policy),
			true, false,
		},
		{
			"late recovered capacity rejection",
			append(append([]string{}, valid...), capacity),
			true, false,
		},
		{
			"extra recovered capacity TCP success",
			append(append([]string{}, valid...), valid[0]),
			true, false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			lifecycle := validLifecycleRecords(t)

			records := append([]string{}, lifecycle[:4]...)
			records = append(records, initialFlowRecords(t)...)
			records = append(records, lifecycle[4:]...)
			records = append(records, test.flows...)

			result, err := evaluateHostFlowReadiness(
				lifecycleSnapshot(t, records),
				test.capacity,
			)
			if err != nil {
				t.Fatalf("recovered flow readiness failed: %v", err)
			}

			if !result.initial || result.recovered != test.want {
				t.Fatalf(
					"initial = %t, recovered = %t, want recovered = %t",
					result.initial,
					result.recovered,
					test.want,
				)
			}

			if result.lifecycle.phase != hostLifecycleRecovered {
				t.Fatal("recovered lifecycle state not preserved")
			}
		})
	}
}

func TestEvaluateHostFlowReadinessInvalid(t *testing.T) {
	valid := initialFlowRecords(t)

	tests := []struct {
		name string
		flow string
	}{
		{
			"foreign host instance",
			strings.Replace(
				valid[0], lifecycleInstance, "foreign-instance", 1,
			),
		},
		{
			"foreign VM",
			strings.Replace(
				valid[0], lifecycleVM, "foreign-guest", 1,
			),
		},
		{
			"unexpected runtime",
			strings.Replace(
				valid[0], `"runtime.id":1`, `"runtime.id":2`, 1,
			),
		},
		{
			"noninteger runtime",
			strings.Replace(
				valid[0], `"runtime.id":1`, `"runtime.id":1.5`, 1,
			),
		},
		{
			"invalid UDP counter",
			strings.Replace(
				valid[2], `"received_datagrams":3`,
				`"received_datagrams":-1`, 1,
			),
		},
		{
			"missing UDP counter",
			strings.Replace(
				valid[2], `"received_datagrams":3,`, "", 1,
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			records := append([]string{}, validLifecycleRecords(t)[:4]...)
			records = append(records, valid...)
			records = append(records, test.flow)

			result, err := evaluateHostFlowReadiness(
				lifecycleSnapshot(t, records),
				false,
			)

			if !errors.Is(err, errInvalidHostFlowEvidence) {
				t.Errorf(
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

func TestEvaluateHostFlowReadinessMalformed(t *testing.T) {
	records := append([]string{}, validLifecycleRecords(t)[:4]...)
	records = append(records, initialFlowRecords(t)...)
	records = append(records, "invalid-json")

	result, err := evaluateHostFlowReadiness(
		lifecycleSnapshot(t, records),
		false,
	)

	if !errors.Is(err, evidence.ErrInvalidRecord) {
		t.Fatalf("error = %v, want %v", err, evidence.ErrInvalidRecord)
	}

	if result != (hostFlowReadiness{}) {
		t.Fatal("malformed evidence returned partial readiness")
	}
}

func initialFlowRecords(t *testing.T) []string {
	t.Helper()

	return []string{
		hostFlowRecord(t, 1, "flow.closed", "tcp", "success", 0, 0),
		hostFlowRecord(t, 1, "flow.closed", "tcp", "success", 0, 0),
		hostFlowRecord(t, 1, "flow.closed", "udp", "idle_timeout", 3, 3),
		hostFlowRecord(t, 1, "flow.rejected", "tcp", "policy", 0, 0),
		hostFlowRecord(t, 1, "flow.rejected", "udp", "policy", 0, 0),
	}
}

func recoveredFlowRecords(t *testing.T) []string {
	t.Helper()

	return []string{
		hostFlowRecord(t, 2, "flow.closed", "tcp", "success", 0, 0),
		hostFlowRecord(t, 2, "flow.closed", "tcp", "success", 0, 0),
		hostFlowRecord(t, 2, "flow.closed", "udp", "idle_timeout", 1, 1),
	}
}

func replaceFlowRecord(
	records []string,
	index int,
	replacement string,
) []string {
	result := append([]string{}, records...)
	result[index] = replacement

	return result
}

func hostFlowRecord(
	t *testing.T,
	runtimeID uint64,
	message string,
	protocol string,
	classification string,
	sent uint64,
	received uint64,
) string {
	t.Helper()

	fields := map[string]any{
		"msg":                 message,
		"service.name":        "hyperv-connect",
		"service.instance.id": lifecycleInstance,
		"vm.id":               lifecycleVM,
		"runtime.id":          runtimeID,
		"protocol":            protocol,
	}

	if message == "flow.closed" {
		fields["outcome"] = classification

		if protocol == "udp" {
			fields["sent_datagrams"] = sent
			fields["received_datagrams"] = received
		}
	} else {
		fields["reason"] = classification
	}

	data, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}
