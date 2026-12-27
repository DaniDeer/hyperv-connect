package host

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

const (
	capacityTestBaselineEnd    = 10
	capacityTestSaturationEnd  = 13
	capacityTestReadmissionEnd = 18
)

func capacityTestTime(seconds int) time.Time {
	return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC).
		Add(time.Duration(seconds) * time.Second)
}

func capacityTestEvent(
	seconds int,
	runtime uint64,
	message string,
	fields string,
) string {
	identity := ""

	if runtime != 0 {
		identity = fmt.Sprintf(
			`,"vm.id":"capacity-vm","runtime.id":%d`,
			runtime,
		)
	}

	return fmt.Sprintf(
		`{"time":%q,"msg":%q,"service.name":"hyperv-connect","service.instance.id":"capacity-instance"%s%s}`,
		capacityTestTime(seconds).Format(time.RFC3339Nano),
		message,
		identity,
		fields,
	)
}

func capacityTestFlow(
	seconds int,
	runtime uint64,
	protocol string,
	outcome string,
) string {
	return capacityTestEvent(
		seconds,
		runtime,
		"flow.closed",
		fmt.Sprintf(
			`,"protocol":%q,"outcome":%q,"sent_datagrams":3,"received_datagrams":3`,
			protocol,
			outcome,
		),
	)
}

func capacityTestRejection(
	seconds int,
	runtime uint64,
	protocol string,
	reason string,
) string {
	return capacityTestEvent(
		seconds,
		runtime,
		"flow.rejected",
		fmt.Sprintf(`,"protocol":%q,"reason":%q`, protocol, reason),
	)
}

func capacityTestMetric(
	seconds int,
	runtime uint64,
	tcpActive uint64,
	udpActive uint64,
	tcpRequests uint64,
	udpRequests uint64,
	tcpRejected uint64,
	udpRejected uint64,
) string {
	return capacityTestEvent(
		seconds,
		runtime,
		"metrics.snapshot",
		fmt.Sprintf(
			`,"trigger":"periodic","snapshot":{"metrics":[`+
				`{"name":"hyperv_connect.flow.active","attributes":{"protocol":"tcp"},"value":%d},`+
				`{"name":"hyperv_connect.flow.active","attributes":{"protocol":"udp"},"value":%d},`+
				`{"name":"hyperv_connect.flow.requests","attributes":{"protocol":"tcp"},"value":%d},`+
				`{"name":"hyperv_connect.flow.requests","attributes":{"protocol":"udp"},"value":%d},`+
				`{"name":"hyperv_connect.flow.rejections","attributes":{"protocol":"tcp","reason":"capacity"},"value":%d},`+
				`{"name":"hyperv_connect.flow.rejections","attributes":{"protocol":"udp","reason":"capacity"},"value":%d}]}`,
			tcpActive,
			udpActive,
			tcpRequests,
			udpRequests,
			tcpRejected,
			udpRejected,
		),
	)
}

func capacityTestTimeline() []string {
	return []string{
		// Initial runtime and initial connectivity.
		capacityTestEvent(0, 0, "host.started", ""),
		capacityTestEvent(1, 0, "host.waiting", ""),
		capacityTestEvent(2, 1, "vm.connected", ""),
		capacityTestEvent(3, 1, "runtime.started", ""),
		capacityTestFlow(4, 1, "tcp", "success"),
		capacityTestFlow(5, 1, "tcp", "success"),
		capacityTestRejection(6, 1, "tcp", "policy"),
		capacityTestRejection(7, 1, "udp", "policy"),
		capacityTestFlow(8, 1, "udp", "idle_timeout"),

		// Initial capacity baseline.
		capacityTestMetric(9, 1, 0, 1, 5, 4, 0, 0),

		// Saturation.
		capacityTestRejection(10, 1, "tcp", "capacity"),
		capacityTestRejection(11, 1, "udp", "capacity"),
		capacityTestMetric(12, 1, 1, 1, 7, 6, 1, 1),

		// Successful readmission, including one preliminary retry.
		capacityTestFlow(13, 1, "tcp", "success"),
		capacityTestRejection(14, 1, "tcp", "capacity"),
		capacityTestFlow(15, 1, "tcp", "success"),
		capacityTestFlow(16, 1, "udp", "idle_timeout"),
		capacityTestMetric(17, 1, 0, 0, 9, 7, 2, 1),

		// Active flows immediately before recovery.
		capacityTestMetric(18, 1, 1, 1, 10, 8, 2, 1),
		capacityTestFlow(19, 1, "tcp", "cancelled"),
		capacityTestFlow(20, 1, "udp", "cancelled"),
		capacityTestEvent(21, 1, "runtime.stopped", `,"active_handlers":0`),
		capacityTestEvent(22, 1, "runtime.cleanup.completed", ""),
		capacityTestEvent(23, 0, "host.waiting", ""),

		// Recovered runtime.
		capacityTestEvent(24, 2, "vm.connected", ""),
		capacityTestEvent(25, 2, "runtime.started", ""),
		capacityTestFlow(26, 2, "tcp", "success"),
		capacityTestFlow(27, 2, "tcp", "success"),
		capacityTestFlow(28, 2, "udp", "idle_timeout"),
	}
}

func capacityTestSnapshot(t *testing.T, records []string) evidence.Snapshot {
	t.Helper()

	file, err := os.CreateTemp(t.TempDir(), "capacity-*.jsonl")
	if err != nil {
		t.Fatal(err)
	}

	_, writeErr := file.WriteString(strings.Join(records, "\n") + "\n")
	closeErr := file.Close()

	if writeErr != nil {
		t.Fatal(writeErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}

	snapshot, err := evidence.ReadLiveSnapshot(file.Name())
	if err != nil {
		t.Fatal(err)
	}

	return snapshot
}

func capacityTestAcquireBaseline(t *testing.T) hostCapacityBaseline {
	t.Helper()

	records := capacityTestTimeline()

	baseline, ready, err := findHostCapacityBaseline(
		capacityTestSnapshot(t, records[:capacityTestBaselineEnd]),
		capacityTestTime(9),
	)

	if err != nil || !ready {
		t.Fatalf("capacity baseline unavailable: ready=%t, error=%v", ready, err)
	}

	return baseline
}

func TestFindHostCapacityBaselineValid(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	if baseline.instanceID != "capacity-instance" ||
		baseline.vmID != "capacity-vm" ||
		baseline.runtimeID != 1 ||
		!baseline.timestamp.Equal(capacityTestTime(9)) {
		t.Fatal("baseline identity not preserved")
	}

	want := hostCapacityCounters{
		tcpActive:   0,
		udpActive:   1,
		tcpRequests: 5,
		udpRequests: 4,
	}

	if baseline.counters != want {
		t.Fatalf("baseline counters = %+v, want %+v", baseline.counters, want)
	}
}

func TestFindHostCapacityBaselinePending(t *testing.T) {
	tests := []struct {
		name   string
		record string
		now    int
		omit   bool
	}{
		{
			name: "missing snapshot",
			now:  9,
			omit: true,
		},
		{
			name:   "stale snapshot",
			record: capacityTestMetric(9, 1, 0, 1, 5, 4, 0, 0),
			now:    25,
		},
		{
			name:   "future snapshot",
			record: capacityTestMetric(9, 1, 0, 1, 5, 4, 0, 0),
			now:    8,
		},
		{
			name:   "before UDP expiration",
			record: capacityTestMetric(7, 1, 0, 1, 5, 4, 0, 0),
			now:    9,
		},
		{
			name:   "occupied TCP capacity",
			record: capacityTestMetric(9, 1, 1, 1, 5, 4, 0, 0),
			now:    9,
		},
		{
			name:   "missing active UDP",
			record: capacityTestMetric(9, 1, 0, 0, 5, 4, 0, 0),
			now:    9,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			records := capacityTestTimeline()[:capacityTestBaselineEnd-1]

			if !tt.omit {
				records = append(records, tt.record)
			}

			baseline, ready, err := findHostCapacityBaseline(
				capacityTestSnapshot(t, records),
				capacityTestTime(tt.now),
			)

			if err != nil {
				t.Fatal(err)
			}

			if ready || baseline.runtimeID != 0 {
				t.Fatal("ineligible baseline accepted")
			}
		})
	}
}

func TestEvaluateHostCapacityStages(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)
	records := capacityTestTimeline()

	tests := []struct {
		name string
		end  int
		now  int
		want hostCapacityReadiness
	}{
		{
			name: "baseline only",
			end:  capacityTestBaselineEnd,
			now:  9,
		},
		{
			name: "saturated",
			end:  capacityTestSaturationEnd,
			now:  12,
			want: hostCapacityReadiness{
				saturated:       true,
				freshSaturation: true,
			},
		},
		{
			name: "historical saturation",
			end:  capacityTestSaturationEnd,
			now:  28,
			want: hostCapacityReadiness{
				saturated: true,
			},
		},
		{
			name: "readmitted",
			end:  capacityTestReadmissionEnd,
			now:  17,
			want: hostCapacityReadiness{
				saturated:       true,
				freshSaturation: true,
				readmitted:      true,
			},
		},
		{
			name: "recovered",
			end:  len(records),
			now:  28,
			want: hostCapacityReadiness{
				saturated:  true,
				readmitted: true,
				recovered:  true,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := evaluateHostCapacity(
				capacityTestSnapshot(t, records[:tt.end]),
				baseline,
				capacityTestTime(tt.now),
			)

			if err != nil {
				t.Fatalf("evaluateHostCapacity() failed: %v", err)
			}

			if result != tt.want {
				t.Fatalf("capacity result = %+v, want %+v", result, tt.want)
			}
		})
	}
}

func TestEvaluateHostCapacityInvalidSaturation(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	tests := []struct {
		name  string
		index int
		value string
	}{
		{
			"missing TCP rejection",
			10,
			capacityTestEvent(10, 1, "unrelated.event", ""),
		},
		{
			"missing UDP rejection",
			11,
			capacityTestEvent(11, 1, "unrelated.event", ""),
		},
		{
			"wrong request counters",
			12,
			capacityTestMetric(12, 1, 1, 1, 8, 6, 1, 1),
		},
		{
			"missing simultaneous flows",
			12,
			capacityTestMetric(12, 1, 0, 1, 7, 6, 1, 1),
		},
		{
			"missing rejection counter",
			12,
			capacityTestMetric(12, 1, 1, 1, 7, 6, 0, 1),
		},
		{
			"unexpected TCP policy rejection",
			10,
			capacityTestRejection(10, 1, "tcp", "policy"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			records := capacityTestTimeline()[:capacityTestSaturationEnd]
			records[tt.index] = tt.value

			result, err := evaluateHostCapacity(
				capacityTestSnapshot(t, records),
				baseline,
				capacityTestTime(12),
			)

			if err == nil && (result.saturated || result.freshSaturation) {
				t.Fatal("invalid capacity saturation accepted")
			}
		})
	}
}

func TestEvaluateHostCapacityInvalidReadmission(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	tests := []struct {
		name  string
		index int
		value string
	}{
		{
			"TCP remains active",
			17,
			capacityTestMetric(17, 1, 1, 0, 9, 7, 2, 1),
		},
		{
			"incorrect TCP requests",
			17,
			capacityTestMetric(17, 1, 0, 0, 10, 7, 2, 1),
		},
		{
			"incorrect TCP rejection count",
			17,
			capacityTestMetric(17, 1, 0, 0, 9, 7, 1, 1),
		},
		{
			"missing UDP readmission request",
			17,
			capacityTestMetric(17, 1, 0, 0, 9, 6, 2, 1),
		},
		{
			"missing UDP expiration",
			16,
			capacityTestEvent(16, 1, "unrelated.event", ""),
		},
		{
			"missing TCP success",
			15,
			capacityTestEvent(15, 1, "unrelated.event", ""),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			records := capacityTestTimeline()[:capacityTestReadmissionEnd]
			records[tt.index] = tt.value

			result, err := evaluateHostCapacity(
				capacityTestSnapshot(t, records),
				baseline,
				capacityTestTime(17),
			)

			if err == nil && (result.readmitted || result.recovered) {
				t.Fatal("invalid capacity readmission accepted")
			}
		})
	}
}

func TestEvaluateHostCapacityInvalidRecovery(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	tests := []struct {
		name  string
		index int
		value string
	}{
		{
			"missing active TCP",
			18,
			capacityTestMetric(18, 1, 0, 1, 10, 8, 2, 1),
		},
		{
			"missing active UDP",
			18,
			capacityTestMetric(18, 1, 1, 0, 10, 8, 2, 1),
		},
		{
			"missing TCP cancellation",
			19,
			capacityTestEvent(19, 1, "unrelated.event", ""),
		},
		{
			"missing UDP cancellation",
			20,
			capacityTestEvent(20, 1, "unrelated.event", ""),
		},
		{
			"missing recovered TCP",
			27,
			capacityTestEvent(27, 2, "unrelated.event", ""),
		},
		{
			"missing recovered UDP",
			28,
			capacityTestEvent(28, 2, "unrelated.event", ""),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			records := capacityTestTimeline()
			records[tt.index] = tt.value

			result, err := evaluateHostCapacity(
				capacityTestSnapshot(t, records),
				baseline,
				capacityTestTime(28),
			)

			if err == nil && result.recovered {
				t.Fatal("invalid capacity recovery accepted")
			}
		})
	}
}

func TestEvaluateHostCapacityIdentity(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	for _, field := range []struct {
		old string
		new string
	}{
		{`"capacity-instance"`, `"foreign-instance"`},
		{`"capacity-vm"`, `"foreign-vm"`},
		{`"runtime.id":1`, `"runtime.id":2`},
	} {
		records := capacityTestTimeline()[:capacityTestSaturationEnd]

		records[12] = strings.Replace(
			records[12],
			field.old,
			field.new,
			1,
		)

		result, err := evaluateHostCapacity(
			capacityTestSnapshot(t, records),
			baseline,
			capacityTestTime(12),
		)

		if err == nil || result != (hostCapacityReadiness{}) {
			t.Fatal("foreign metric identity accepted")
		}
	}
}

func TestEvaluateHostCapacityMissingBaseline(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	records := capacityTestTimeline()

	records[9] = capacityTestEvent(9, 1, "unrelated.event", "")

	result, err := evaluateHostCapacity(
		capacityTestSnapshot(t, records),
		baseline,
		capacityTestTime(28),
	)

	if err == nil || result != (hostCapacityReadiness{}) {
		t.Fatal("capacity evidence accepted without observable baseline")
	}

	result, err = evaluateHostCapacity(
		capacityTestSnapshot(t, capacityTestTimeline()),
		hostCapacityBaseline{},
		capacityTestTime(28),
	)

	if err == nil || result != (hostCapacityReadiness{}) {
		t.Fatal("capacity evidence accepted with zero-valued baseline")
	}
}
