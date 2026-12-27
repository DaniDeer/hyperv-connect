package host

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

const hostMetricTestRecord = `{
	"time":"2026-12-23T12:00:00Z",
	"msg":"metrics.snapshot",
	"service.name":"hyperv-connect",
	"service.instance.id":"instance-one",
	"vm.id":"vm-one",
	"runtime.id":1,
	"trigger":"periodic",
	"snapshot":{"metrics":[
		{"name":"hyperv_connect.flow.active","attributes":{"protocol":"tcp"},"value":0},
		{"name":"hyperv_connect.flow.active","attributes":{"protocol":"udp"},"value":1},
		{"name":"hyperv_connect.flow.requests","attributes":{"protocol":"tcp"},"value":42},
		{"name":"hyperv_connect.flow.rejections","attributes":{"protocol":"tcp","reason":"capacity"},"value":7},
		{"name":"hyperv_connect.flow.rejections","attributes":{"protocol":"tcp","reason":"policy"},"value":3},
		{"name":"hyperv_connect.flow.requests","attributes":{"protocol":"udp"},"value":9223372036854775807}
	]}
}`

func decodeHostMetricTestRecord(t *testing.T, data string) evidence.Record {
	t.Helper()

	file, err := os.CreateTemp(t.TempDir(), "metrics-*.jsonl")
	if err != nil {
		t.Fatal(err)
	}

	// Encode a single complete JSON record.
	data = strings.ReplaceAll(data, "\n", "")

	_, writeErr := file.WriteString(data + "\n")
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

	var record evidence.Record

	if err := snapshot.VisitRecords(func(value evidence.Record) error {
		record = value
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	return record
}

func TestReadHostMetricSnapshotValid(t *testing.T) {
	record := decodeHostMetricTestRecord(t, hostMetricTestRecord)

	snapshot, err := readHostMetricSnapshot(record)
	if err != nil {
		t.Fatalf("readHostMetricSnapshot() failed: %v", err)
	}

	if snapshot.instanceID != "instance-one" ||
		snapshot.vmID != "vm-one" ||
		snapshot.runtimeID != 1 ||
		snapshot.trigger != "periodic" ||
		!snapshot.timestamp.Equal(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)) ||
		len(snapshot.metrics) != 6 {
		t.Fatal("metric snapshot identity or contents not preserved")
	}
}

func TestReadHostMetricSnapshotInvalid(t *testing.T) {
	tests := []struct {
		name string
		old  string
		new  string
	}{
		{"message", `"metrics.snapshot"`, `"flow.closed"`},
		{"service", `"hyperv-connect"`, `"other-service"`},
		{"instance", `"instance-one"`, `""`},
		{"blank instance", `"instance-one"`, `" "`},
		{"vm", `"vm-one"`, `""`},
		{"runtime zero", `"runtime.id":1`, `"runtime.id":0`},
		{"runtime string", `"runtime.id":1`, `"runtime.id":"1"`},
		{"runtime fraction", `"runtime.id":1`, `"runtime.id":1.5`},
		{"timestamp", `"2026-12-23T12:00:00Z"`, `"invalid"`},
		{"timestamp missing zone", `"2026-12-23T12:00:00Z"`, `"2026-12-23T12:00:00"`},
		{"trigger", `"periodic"`, `""`},
		{"wrong metrics field", `"metrics":[`, `"other":[`},
		{"wrong snapshot field", `"snapshot":`, `"other":`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := strings.Replace(hostMetricTestRecord, tt.old, tt.new, 1)
			record := decodeHostMetricTestRecord(t, data)

			snapshot, err := readHostMetricSnapshot(record)

			if !errors.Is(err, errInvalidHostMetricEvidence) {
				t.Fatalf("unexpected error: %v", err)
			}

			if snapshot.runtimeID != 0 || snapshot.metrics != nil {
				t.Fatal("invalid snapshot returned partial evidence")
			}
		})
	}
}

func TestReadHostMetricSnapshotTriggers(t *testing.T) {
	for _, trigger := range []string{"periodic", "shutdown"} {
		t.Run(trigger, func(t *testing.T) {
			data := strings.Replace(
				hostMetricTestRecord,
				`"periodic"`,
				`"`+trigger+`"`,
				1,
			)

			record := decodeHostMetricTestRecord(t, data)
			snapshot, err := readHostMetricSnapshot(record)

			if err != nil {
				t.Fatalf("metric snapshot rejected: %v", err)
			}

			if snapshot.trigger != trigger {
				t.Fatal("metric trigger not preserved")
			}
		})
	}
}

func TestHostMetricSnapshotFlowCounter(t *testing.T) {
	record := decodeHostMetricTestRecord(t, hostMetricTestRecord)

	snapshot, err := readHostMetricSnapshot(record)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		protocol string
		name     string
		reason   string
		value    uint64
		found    bool
	}{
		{"tcp", "active", "", 0, true},
		{"udp", "active", "", 1, true},
		{"tcp", "requests", "", 42, true},
		{"tcp", "rejections", "capacity", 7, true},
		{"tcp", "rejections", "policy", 3, true},
		{"udp", "requests", "", 9223372036854775807, true},
		{"udp", "rejections", "capacity", 0, false},
		{"tcp", "unknown", "", 0, false},
		{"TCP", "active", "", 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.protocol+"/"+tt.name+"/"+tt.reason, func(t *testing.T) {
			value, found, err := snapshot.flowCounter(
				tt.protocol,
				tt.name,
				tt.reason,
			)

			if err != nil {
				t.Fatal(err)
			}

			if value != tt.value || found != tt.found {
				t.Fatalf(
					"flowCounter() = (%d, %t), want (%d, %t)",
					value, found, tt.value, tt.found,
				)
			}
		})
	}
}

func TestHostMetricSnapshotInvalidCounter(t *testing.T) {
	tests := []struct {
		name string
		old  string
		new  string
	}{
		{"negative", `"value":42`, `"value":-1`},
		{"fraction", `"value":42`, `"value":1.5`},
		{"exponent", `"value":42`, `"value":1e2`},
		{"string", `"value":42`, `"value":"42"`},
		{"null", `"value":42`, `"value":null`},
		{"missing", `"value":42`, `"other":42`},
		{"overflow", `"value":42`, `"value":9223372036854775808`},
		{
			"duplicate",
			`"value":42}`,
			`"value":42},{"name":"hyperv_connect.flow.requests","attributes":{"protocol":"tcp"},"value":43}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := strings.Replace(hostMetricTestRecord, tt.old, tt.new, 1)
			record := decodeHostMetricTestRecord(t, data)

			snapshot, err := readHostMetricSnapshot(record)
			if err != nil {
				t.Fatal(err)
			}

			value, found, err := snapshot.flowCounter("tcp", "requests", "")

			if !errors.Is(err, errInvalidHostMetricEvidence) {
				t.Fatalf("unexpected error: %v", err)
			}

			if value != 0 || found {
				t.Fatal("invalid counter returned partial evidence")
			}
		})
	}
}

func TestHostMetricSnapshotAmbiguousReason(t *testing.T) {
	record := decodeHostMetricTestRecord(t, hostMetricTestRecord)

	snapshot, err := readHostMetricSnapshot(record)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = snapshot.flowCounter("tcp", "rejections", "")

	if !errors.Is(err, errInvalidHostMetricEvidence) {
		t.Fatalf("ambiguous counter error = %v", err)
	}
}

func TestHostMetricSnapshotFreshness(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name  string
		stamp time.Time
		fresh bool
	}{
		{"current", now, true},
		{"within", now.Add(-10 * time.Second), true},
		{"boundary", now.Add(-15 * time.Second), true},
		{"expired", now.Add(-15*time.Second - time.Nanosecond), false},
		{"future", now.Add(time.Nanosecond), false},
		{"missing", time.Time{}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snapshot := hostMetricSnapshot{timestamp: tt.stamp}

			if got := snapshot.fresh(now); got != tt.fresh {
				t.Errorf("fresh() = %t, want %t", got, tt.fresh)
			}
		})
	}
}
