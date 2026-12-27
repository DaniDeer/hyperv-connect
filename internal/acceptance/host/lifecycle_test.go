package host

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

const (
	lifecycleInstance = "0123456789abcdef0123456789abcdef"
	lifecycleVM       = "opaque-guest-reference"
)

func TestEvaluateHostLifecycleValid(t *testing.T) {
	records := validLifecycleRecords(t)

	phases := []hostLifecyclePhase{
		hostLifecycleEmpty,
		hostLifecycleStarted,
		hostLifecycleWaiting,
		hostLifecycleConnected,
		hostLifecycleRuntimeReady,
		hostLifecycleRuntimeStopped,
		hostLifecycleRuntimeCleaned,
		hostLifecycleRewaiting,
		hostLifecycleReconnected,
		hostLifecycleRecovered,
	}

	for index, phase := range phases {
		snapshot := lifecycleSnapshot(t, records[:index])

		result, err := evaluateHostLifecycle(snapshot)
		if err != nil {
			t.Fatalf("prefix %d: lifecycle failed: %v", index, err)
		}

		want := hostLifecycle{
			phase: phase,
		}

		if index >= 1 {
			want.instanceID = lifecycleInstance
		}

		if index >= 3 {
			want.vmID = lifecycleVM
			want.runtimeID = 1
		}

		if index >= 8 {
			want.runtimeID = 2
		}

		if result != want {
			t.Errorf(
				"prefix %d: lifecycle = %+v, want %+v",
				index,
				result,
				want,
			)
		}
	}
}

func TestEvaluateHostLifecycleUnrelatedRecords(t *testing.T) {
	records := validLifecycleRecords(t)

	document := []string{
		`{"msg":"unrelated.diagnostic"}`,
		records[0],
		records[1],
		records[2],
		records[3],
		`{"msg":"flow.closed","protocol":"tcp"}`,
		records[4],
		records[5],
		records[6],
		records[7],
		records[8],
		`{"msg":"metrics.snapshot"}`,
	}

	result, err := evaluateHostLifecycle(
		lifecycleSnapshot(t, document),
	)
	if err != nil {
		t.Fatalf("lifecycle failed: %v", err)
	}

	if result.phase != hostLifecycleRecovered {
		t.Fatalf("unexpected lifecycle phase: %v", result.phase)
	}
}

func TestEvaluateHostLifecycleInvalid(t *testing.T) {
	valid := validLifecycleRecords(t)

	tests := []struct {
		name    string
		records []string
	}{
		{
			"waiting before startup",
			[]string{valid[1]},
		},
		{
			"duplicate startup",
			[]string{valid[0], valid[0]},
		},
		{
			"duplicate waiting",
			[]string{valid[0], valid[1], valid[1]},
		},
		{
			"connection before waiting",
			[]string{valid[0], valid[2]},
		},
		{
			"unexpected initial runtime identity",
			[]string{valid[0], valid[1], valid[7]},
		},
		{
			"runtime startup before connection",
			[]string{valid[0], valid[1], valid[3]},
		},
		{
			"cleanup before runtime stop",
			append(append([]string{}, valid[:4]...), valid[5]),
		},
		{
			"rewaiting before cleanup",
			append(append([]string{}, valid[:5]...), valid[6]),
		},
		{
			"reconnection before cleanup",
			append(append([]string{}, valid[:5]...), valid[7]),
		},
		{
			"third connection",
			append(
				append([]string{}, valid...),
				lifecycleRecord(t, "vm.connected", 3, lifecycleVM),
			),
		},
		{
			"host stopped prematurely",
			append(
				append([]string{}, valid[:4]...),
				lifecycleRecord(t, "host.stopped", 0, ""),
			),
		},
		{
			"host failed",
			append(
				append([]string{}, valid[:2]...),
				lifecycleRecord(t, "host.failed", 0, ""),
			),
		},
		{
			"runtime initialization failed",
			append(
				append([]string{}, valid[:3]...),
				lifecycleRecord(
					t,
					"runtime.initialization.failed",
					1,
					lifecycleVM,
				),
			),
		},
		{
			"recovered runtime stopped prematurely",
			append(
				append([]string{}, valid...),
				lifecycleRecord(t, "runtime.stopped", 2, lifecycleVM),
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := evaluateHostLifecycle(
				lifecycleSnapshot(t, test.records),
			)

			if !errors.Is(err, errInvalidHostLifecycle) {
				t.Errorf(
					"error = %v, want %v",
					err,
					errInvalidHostLifecycle,
				)
			}

			if result != (hostLifecycle{}) {
				t.Fatal("invalid observation returned lifecycle state")
			}
		})
	}
}

func TestEvaluateHostLifecycleInvalidIdentity(t *testing.T) {
	tests := []struct {
		name string
		at   int
		old  string
		new  string
	}{
		{
			"unexpected service name",
			0,
			`"service.name":"hyperv-connect"`,
			`"service.name":"another-service"`,
		},
		{
			"empty instance identity",
			0,
			`"` + lifecycleInstance + `"`,
			`""`,
		},
		{
			"changed instance identity",
			1,
			lifecycleInstance,
			"fedcba9876543210fedcba9876543210",
		},
		{
			"missing runtime identity",
			2,
			`"runtime.id":1,`,
			"",
		},
		{
			"noninteger runtime identity",
			2,
			`"runtime.id":1`,
			`"runtime.id":1.0`,
		},
		{
			"runtime start identity mismatch",
			3,
			`"runtime.id":1`,
			`"runtime.id":2`,
		},
		{
			"empty VM identity",
			2,
			`"` + lifecycleVM + `"`,
			`""`,
		},
		{
			"changed VM identity",
			7,
			lifecycleVM,
			"another-guest-reference",
		},
		{
			"runtime not drained",
			4,
			`"active_handlers":0`,
			`"active_handlers":1`,
		},
		{
			"missing drained counter",
			4,
			`"active_handlers":0,`,
			"",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			records := validLifecycleRecords(t)

			if strings.Count(records[test.at], test.old) != 1 {
				t.Fatal("invalid regression fixture")
			}

			records[test.at] = strings.Replace(
				records[test.at],
				test.old,
				test.new,
				1,
			)

			result, err := evaluateHostLifecycle(
				lifecycleSnapshot(t, records),
			)

			if !errors.Is(err, errInvalidHostLifecycle) {
				t.Errorf(
					"error = %v, want %v",
					err,
					errInvalidHostLifecycle,
				)
			}

			if result != (hostLifecycle{}) {
				t.Fatal("invalid identity returned lifecycle state")
			}
		})
	}
}

func TestEvaluateHostLifecycleMalformedEvidence(t *testing.T) {
	records := validLifecycleRecords(t)

	records = append(records, "invalid-json")

	result, err := evaluateHostLifecycle(
		lifecycleSnapshot(t, records),
	)

	if !errors.Is(err, evidence.ErrInvalidRecord) {
		t.Fatalf("error = %v, want %v", err, evidence.ErrInvalidRecord)
	}

	if result != (hostLifecycle{}) {
		t.Fatal("malformed evidence returned lifecycle state")
	}
}

func validLifecycleRecords(t *testing.T) []string {
	t.Helper()

	return []string{
		lifecycleRecord(t, "host.started", 0, ""),
		lifecycleRecord(t, "host.waiting", 0, ""),
		lifecycleRecord(t, "vm.connected", 1, lifecycleVM),
		lifecycleRecord(t, "runtime.started", 1, lifecycleVM),
		lifecycleRecord(t, "runtime.stopped", 1, lifecycleVM),
		lifecycleRecord(t, "runtime.cleanup.completed", 1, lifecycleVM),
		lifecycleRecord(t, "host.waiting", 0, ""),
		lifecycleRecord(t, "vm.connected", 2, lifecycleVM),
		lifecycleRecord(t, "runtime.started", 2, lifecycleVM),
	}
}

func lifecycleRecord(
	t *testing.T,
	message string,
	runtimeID uint64,
	vmID string,
) string {
	t.Helper()

	fields := map[string]any{
		"msg":                 message,
		"service.name":        "hyperv-connect",
		"service.instance.id": lifecycleInstance,
	}

	if runtimeID != 0 {
		fields["runtime.id"] = runtimeID
		fields["vm.id"] = vmID
	}

	if message == "runtime.stopped" {
		fields["active_handlers"] = 0
	}

	data, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func lifecycleSnapshot(
	t *testing.T,
	records []string,
) evidence.Snapshot {
	t.Helper()

	path := filepath.Join(t.TempDir(), "host.jsonl")

	var document string

	if len(records) > 0 {
		document = strings.Join(records, "\n") + "\n"
	}

	if err := os.WriteFile(
		path,
		[]byte(document),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	snapshot, err := evidence.ReadLiveSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}

	return snapshot
}
