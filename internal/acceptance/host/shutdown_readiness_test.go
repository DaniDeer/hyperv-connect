package host

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

func shutdownTestMetric(
	second int,
	tcpActive, udpActive, tcpRequests, udpRequests uint64,
) string {
	return capacityTestMetric(
		second,
		2,
		tcpActive,
		udpActive,
		tcpRequests,
		udpRequests,
		0,
		0,
	)
}

func shutdownTestRecords(records ...string) []string {
	return append(capacityTestTimeline(), records...)
}

func shutdownTestBaseline(t *testing.T) hostShutdownBaseline {
	t.Helper()

	baseline, ready, err := findHostShutdownBaseline(
		capacityTestSnapshot(t, shutdownTestRecords(
			shutdownTestMetric(29, 0, 0, 5, 3),
		)),
		capacityTestTime(30),
	)

	if err != nil || !ready {
		t.Fatalf("shutdown baseline: ready=%t, error=%v", ready, err)
	}

	return baseline
}

func TestHostShutdownReadinessTimeoutContract(t *testing.T) {
	if hostShutdownBaselineTimeout != 90*time.Second ||
		hostShutdownActiveTimeout != 30*time.Second {
		t.Fatal("shutdown readiness timeout contract changed")
	}
}

func TestHostShutdownBaselineValid(t *testing.T) {
	baseline := shutdownTestBaseline(t)

	if baseline.instanceID != "capacity-instance" ||
		baseline.vmID != "capacity-vm" ||
		baseline.runtimeID != 2 ||
		!baseline.timestamp.Equal(capacityTestTime(29)) ||
		baseline.tcpRequests != 5 ||
		baseline.udpRequests != 3 {
		t.Fatalf("incorrect shutdown baseline: %+v", baseline)
	}
}

func TestHostShutdownBaselinePending(t *testing.T) {
	tests := []struct {
		name    string
		records []string
		now     int
	}{
		{
			"before_recovery",
			capacityTestTimeline()[:capacityTestBaselineEnd],
			9,
		},
		{
			"missing_periodic_snapshot",
			shutdownTestRecords(),
			30,
		},
		{
			"stale_snapshot",
			shutdownTestRecords(shutdownTestMetric(29, 0, 0, 5, 3)),
			45,
		},
		{
			"future_snapshot",
			shutdownTestRecords(shutdownTestMetric(32, 0, 0, 5, 3)),
			30,
		},
		{
			"active_tcp",
			shutdownTestRecords(shutdownTestMetric(29, 1, 0, 5, 3)),
			30,
		},
		{
			"active_udp",
			shutdownTestRecords(shutdownTestMetric(29, 0, 1, 5, 3)),
			30,
		},
		{
			"no_udp_requests",
			shutdownTestRecords(shutdownTestMetric(29, 0, 0, 5, 0)),
			30,
		},
		{
			"historical_inactive_snapshot",
			shutdownTestRecords(
				shutdownTestMetric(29, 0, 0, 5, 3),
				shutdownTestMetric(31, 1, 1, 6, 4),
			),
			32,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ready, err := findHostShutdownBaseline(
				capacityTestSnapshot(t, tc.records),
				capacityTestTime(tc.now),
			)

			if err != nil || ready || got != (hostShutdownBaseline{}) {
				t.Fatalf("pending baseline: %+v, %t, %v", got, ready, err)
			}
		})
	}
}

func TestHostShutdownBaselineFreshnessBoundary(t *testing.T) {
	baseline, ready, err := findHostShutdownBaseline(
		capacityTestSnapshot(t, shutdownTestRecords(
			shutdownTestMetric(29, 0, 0, 5, 3),
		)),
		capacityTestTime(44),
	)

	if err != nil || !ready || baseline.runtimeID != 2 {
		t.Fatalf("freshness boundary rejected: %t, %v", ready, err)
	}
}

func TestHostShutdownBaselineInvalid(t *testing.T) {
	valid := shutdownTestMetric(29, 0, 0, 5, 3)

	tests := []struct {
		name    string
		records []string
	}{
		{
			"wrong_instance",
			shutdownTestRecords(strings.Replace(
				valid, "capacity-instance", "foreign-instance", 1,
			)),
		},
		{
			"wrong_vm",
			shutdownTestRecords(strings.Replace(
				valid, "capacity-vm", "foreign-vm", 1,
			)),
		},
		{
			"wrong_runtime",
			shutdownTestRecords(strings.Replace(
				valid, `"runtime.id":2`, `"runtime.id":3`, 1,
			)),
		},
		{
			"missing_counter",
			shutdownTestRecords(strings.Replace(
				valid, `"value":5`, `"other":5`, 1,
			)),
		},
		{
			"negative_counter",
			shutdownTestRecords(strings.Replace(
				valid, `"value":5`, `"value":-1`, 1,
			)),
		},
		{
			"counter_overflow",
			shutdownTestRecords(strings.Replace(
				valid, `"value":5`, `"value":9223372036854775808`, 1,
			)),
		},
		{
			"tcp_increment_unavailable",
			shutdownTestRecords(
				shutdownTestMetric(29, 0, 0, maxHostFlowCounter, 3),
			),
		},
		{
			"udp_increment_unavailable",
			shutdownTestRecords(
				shutdownTestMetric(29, 0, 0, 5, maxHostFlowCounter),
			),
		},
		{
			"duplicate_metric_timestamp",
			shutdownTestRecords(valid, valid),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ready, err := findHostShutdownBaseline(
				capacityTestSnapshot(t, tc.records),
				capacityTestTime(30),
			)

			if err == nil || ready || got != (hostShutdownBaseline{}) {
				t.Fatalf("invalid baseline: %+v, %t, %v", got, ready, err)
			}
		})
	}
}

func TestHostShutdownActiveValid(t *testing.T) {
	baseline := shutdownTestBaseline(t)
	accepted := capacityTestTime(30)

	active, ready, err := evaluateHostShutdownActive(
		capacityTestSnapshot(t, shutdownTestRecords(
			shutdownTestMetric(29, 0, 0, 5, 3),
			shutdownTestMetric(31, 1, 1, 6, 4),
		)),
		baseline,
		accepted,
		capacityTestTime(32),
	)

	if err != nil || !ready {
		t.Fatalf("active shutdown evidence: ready=%t, error=%v", ready, err)
	}

	if active.baseline != baseline ||
		!active.acceptedAfter.Equal(accepted) ||
		!active.timestamp.Equal(capacityTestTime(31)) {
		t.Fatalf("active observation not preserved: %+v", active)
	}
}

func TestHostShutdownActivePending(t *testing.T) {
	baseline := shutdownTestBaseline(t)

	tests := []struct {
		name    string
		records []string
		now     int
	}{
		{
			"before_receipt",
			[]string{shutdownTestMetric(30, 1, 1, 6, 4)},
			32,
		},
		{
			"no_active_snapshot",
			nil,
			32,
		},
		{
			"stale_snapshot",
			[]string{shutdownTestMetric(31, 1, 1, 6, 4)},
			47,
		},
		{
			"future_snapshot",
			[]string{shutdownTestMetric(34, 1, 1, 6, 4)},
			32,
		},
		{
			"missing_active_tcp",
			[]string{shutdownTestMetric(31, 0, 1, 6, 4)},
			32,
		},
		{
			"missing_active_udp",
			[]string{shutdownTestMetric(31, 1, 0, 6, 4)},
			32,
		},
		{
			"guest_flows_not_admitted",
			[]string{shutdownTestMetric(31, 0, 0, 5, 3)},
			32,
		},
		{
			"historical_active_snapshot",
			[]string{
				shutdownTestMetric(31, 1, 1, 6, 4),
				shutdownTestMetric(32, 0, 0, 6, 4),
			},
			33,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			records := shutdownTestRecords(
				shutdownTestMetric(29, 0, 0, 5, 3),
			)

			records = append(records, tc.records...)

			got, ready, err := evaluateHostShutdownActive(
				capacityTestSnapshot(t, records),
				baseline,
				capacityTestTime(30),
				capacityTestTime(tc.now),
			)

			if err != nil || ready || got != (hostShutdownActive{}) {
				t.Fatalf("pending observation: %+v, %t, %v", got, ready, err)
			}
		})
	}
}

func TestHostShutdownActiveInvalid(t *testing.T) {
	baseline := shutdownTestBaseline(t)
	inactive := shutdownTestMetric(29, 0, 0, 5, 3)
	active := shutdownTestMetric(31, 1, 1, 6, 4)

	tests := []struct {
		name    string
		records []string
	}{
		{
			"missing_baseline",
			shutdownTestRecords(active),
		},
		{
			"changed_baseline",
			shutdownTestRecords(
				shutdownTestMetric(29, 0, 0, 4, 3),
				active,
			),
		},
		{
			"extra_tcp_request",
			shutdownTestRecords(
				inactive,
				shutdownTestMetric(31, 1, 1, 7, 4),
			),
		},
		{
			"extra_udp_request",
			shutdownTestRecords(
				inactive,
				shutdownTestMetric(31, 1, 1, 6, 5),
			),
		},
		{
			"decreasing_request_counter",
			shutdownTestRecords(
				inactive,
				shutdownTestMetric(31, 1, 1, 4, 4),
			),
		},
		{
			"historical_extra_request",
			shutdownTestRecords(
				inactive,
				shutdownTestMetric(30, 1, 1, 7, 4),
				active,
			),
		},
		{
			"wrong_active_runtime",
			shutdownTestRecords(
				inactive,
				strings.Replace(active, `"runtime.id":2`, `"runtime.id":3`, 1),
			),
		},
		{
			"ambiguous_baseline",
			shutdownTestRecords(inactive, inactive, active),
		},
		{
			"premature_shutdown",
			shutdownTestRecords(
				inactive,
				active,
				capacityTestEvent(32, 0, "host.shutdown.requested", ""),
			),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ready, err := evaluateHostShutdownActive(
				capacityTestSnapshot(t, tc.records),
				baseline,
				capacityTestTime(30),
				capacityTestTime(33),
			)

			if err == nil || ready || got != (hostShutdownActive{}) {
				t.Fatalf("invalid observation: %+v, %t, %v", got, ready, err)
			}
		})
	}
}

func TestHostShutdownActiveInvalidBoundary(t *testing.T) {
	baseline := shutdownTestBaseline(t)

	snapshot := capacityTestSnapshot(t, shutdownTestRecords(
		shutdownTestMetric(29, 0, 0, 5, 3),
		shutdownTestMetric(31, 1, 1, 6, 4),
	))

	tests := []struct {
		name     string
		baseline hostShutdownBaseline
		accepted time.Time
	}{
		{"missing_baseline", hostShutdownBaseline{}, capacityTestTime(30)},
		{"missing_boundary", baseline, time.Time{}},
		{"early_boundary", baseline, capacityTestTime(28)},
		{"future_boundary", baseline, capacityTestTime(33)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ready, err := evaluateHostShutdownActive(
				snapshot,
				tc.baseline,
				tc.accepted,
				capacityTestTime(32),
			)

			if err == nil || ready || got != (hostShutdownActive{}) {
				t.Fatalf("invalid boundary: %+v, %t, %v", got, ready, err)
			}
		})
	}
}

func TestHostShutdownReadinessObserver(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	inactiveObserver := readinessTestObserver(
		t,
		shutdownTestRecords(shutdownTestMetric(29, 0, 0, 5, 3)),
		capacityTestTime(30),
	)

	baseline, err := inactiveObserver.waitForShutdownBaseline(ctx)
	if err != nil {
		t.Fatalf("waitForShutdownBaseline(): %v", err)
	}

	if baseline != shutdownTestBaseline(t) {
		t.Fatal("observer did not preserve the qualified baseline")
	}

	activeObserver := readinessTestObserver(
		t,
		shutdownTestRecords(
			shutdownTestMetric(29, 0, 0, 5, 3),
			shutdownTestMetric(31, 1, 1, 6, 4),
		),
		capacityTestTime(32),
	)

	active, err := activeObserver.waitForShutdownActive(
		ctx,
		baseline,
		capacityTestTime(30),
	)

	if err != nil {
		t.Fatalf("waitForShutdownActive(): %v", err)
	}

	if active.baseline != baseline ||
		!active.timestamp.Equal(capacityTestTime(31)) {
		t.Fatal("observer did not preserve active evidence")
	}
}

func TestHostShutdownReadinessProcessExited(t *testing.T) {
	observer := readinessTestObserver(
		t,
		shutdownTestRecords(shutdownTestMetric(29, 0, 0, 5, 3)),
		capacityTestTime(30),
	)

	done := make(chan struct{})
	close(done)
	observer.done = done

	baseline, err := observer.waitForShutdownBaseline(t.Context())

	if !errors.Is(err, evidence.ErrObservedProcessExited) ||
		baseline != (hostShutdownBaseline{}) {
		t.Fatalf("exited process baseline: %+v, %v", baseline, err)
	}
}

func TestHostShutdownReadinessCancellation(t *testing.T) {
	observer := readinessTestObserver(
		t,
		shutdownTestRecords(shutdownTestMetric(29, 0, 0, 5, 3)),
		capacityTestTime(32),
	)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	got, err := observer.waitForShutdownActive(
		ctx,
		shutdownTestBaseline(t),
		capacityTestTime(30),
	)

	if !errors.Is(err, context.Canceled) ||
		got != (hostShutdownActive{}) {
		t.Fatalf("cancelled active observation: %+v, %v", got, err)
	}
}

func TestHostShutdownReadinessDeadline(t *testing.T) {
	observer := readinessTestObserver(
		t,
		shutdownTestRecords(shutdownTestMetric(29, 1, 0, 5, 3)),
		capacityTestTime(30),
	)

	ctx, cancel := context.WithTimeout(
		t.Context(),
		100*time.Millisecond,
	)
	defer cancel()

	got, err := observer.waitForShutdownBaseline(ctx)

	if !errors.Is(err, context.DeadlineExceeded) ||
		got != (hostShutdownBaseline{}) {
		t.Fatalf("expired baseline observation: %+v, %v", got, err)
	}
}
