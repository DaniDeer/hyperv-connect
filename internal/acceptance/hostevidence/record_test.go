package hostevidence

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

const (
	testHostInstanceID = "0123456789abcdef0123456789abcdef"
	testHostVMID       = "abcdef0123456789abcdef0123456789"
	testHostScope      = `,"vm.id":"` + testHostVMID + `","runtime.id":1`
)

func hostEvidenceTestRecord(message, level, fields string) string {
	return fmt.Sprintf(
		`{"time":"2026-12-23T12:00:00.123456789Z","msg":%q,"level":%q,"service.name":"hyperv-connect","service.instance.id":%q%s}`,
		message,
		level,
		testHostInstanceID,
		fields,
	)
}

func hostEvidenceTestSnapshot(t *testing.T, records ...string) evidence.Snapshot {
	t.Helper()

	path := filepath.Join(t.TempDir(), "host.jsonl")
	data := strings.Join(records, "\n") + "\n"

	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	snapshot, err := evidence.ReadFinalSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}

	return snapshot
}

func decodeHostEvidenceTestRecord(t *testing.T, data string) evidence.Record {
	t.Helper()

	snapshot := hostEvidenceTestSnapshot(t, data)

	var record evidence.Record

	if err := snapshot.VisitRecords(func(value evidence.Record) error {
		record = value
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	return record
}

func TestDecodeHostRecordValid(t *testing.T) {
	tests := []struct {
		message   string
		level     string
		fields    string
		runtimeID uint64
		vmID      string
	}{
		{"host.started", "INFO", "", 0, ""},
		{"vm.connected", "INFO", testHostScope, 1, testHostVMID},
		{"runtime.started", "INFO", testHostScope, 1, testHostVMID},
		{"flow.closed", "DEBUG", testHostScope, 1, testHostVMID},
		{"dependency.diagnostic", "ERROR", "", 0, ""},
		{"additional.event", "WARN", "", 0, ""},
	}

	for _, tt := range tests {
		t.Run(tt.message, func(t *testing.T) {
			data := hostEvidenceTestRecord(
				tt.message,
				tt.level,
				tt.fields,
			)

			record := decodeHostEvidenceTestRecord(t, data)

			decoded, err := decodeHostRecord(record)
			if err != nil {
				t.Fatalf("decodeHostRecord() failed: %v", err)
			}

			if decoded.message != tt.message ||
				decoded.level != tt.level ||
				decoded.instanceID != testHostInstanceID ||
				decoded.runtimeID != tt.runtimeID ||
				decoded.vmID != tt.vmID {
				t.Fatal("structured record identity not preserved")
			}

			wantTime := time.Date(
				2026, 12, 23, 12, 0, 0, 123456789, time.UTC,
			)

			if !decoded.timestamp.Equal(wantTime) {
				t.Fatal("record timestamp not preserved")
			}

			message, ok := decoded.record.String("msg")
			if !ok || message != tt.message {
				t.Fatal("underlying structured record not preserved")
			}
		})
	}
}

func TestDecodeHostRecordInvalidEnvelope(t *testing.T) {
	tests := []struct {
		name string
		old  string
		new  string
	}{
		{"empty message", `"host.started"`, `""`},
		{"blank message", `"host.started"`, `" "`},
		{"numeric message", `"host.started"`, `42`},
		{"missing message", `"msg":`, `"other":`},
		{"wrong service", `"hyperv-connect"`, `"other-service"`},
		{"missing service", `"service.name":`, `"other":`},
		{"wrong level", `"INFO"`, `"info"`},
		{"unknown level", `"INFO"`, `"TRACE"`},
		{"missing level", `"level":`, `"other":`},
		{"invalid instance", testHostInstanceID, "invalid"},
		{"uppercase instance", testHostInstanceID, strings.ToUpper(testHostInstanceID)},
		{"missing instance", `"service.instance.id":`, `"other":`},
		{"invalid timestamp", `"2026-12-23T12:00:00.123456789Z"`, `"invalid"`},
		{"missing timestamp", `"time":`, `"other":`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := strings.Replace(
				hostEvidenceTestRecord("host.started", "INFO", ""),
				tt.old,
				tt.new,
				1,
			)

			record := decodeHostEvidenceTestRecord(t, data)

			decoded, err := decodeHostRecord(record)

			if !errors.Is(err, errInvalidHostRecord) {
				t.Fatalf("invalid record error = %v", err)
			}

			if decoded.instanceID != "" || decoded.runtimeID != 0 {
				t.Fatal("invalid record returned partial identity")
			}
		})
	}
}

func TestDecodeHostRecordInvalidScope(t *testing.T) {
	tests := []struct {
		name    string
		message string
		fields  string
	}{
		{"host runtime scope", "host.started", testHostScope},
		{"missing VM", "runtime.started", `,"runtime.id":1`},
		{"missing runtime", "runtime.started", `,"vm.id":"` + testHostVMID + `"`},
		{"null VM", "runtime.started", `,"vm.id":null,"runtime.id":1`},
		{"null runtime", "runtime.started", `,"vm.id":"` + testHostVMID + `","runtime.id":null`},
		{"zero runtime", "runtime.started", strings.Replace(testHostScope, `"runtime.id":1`, `"runtime.id":0`, 1)},
		{"negative runtime", "runtime.started", strings.Replace(testHostScope, `"runtime.id":1`, `"runtime.id":-1`, 1)},
		{"fractional runtime", "runtime.started", strings.Replace(testHostScope, `"runtime.id":1`, `"runtime.id":1.5`, 1)},
		{"string runtime", "runtime.started", strings.Replace(testHostScope, `"runtime.id":1`, `"runtime.id":"1"`, 1)},
		{"invalid VM", "runtime.started", strings.Replace(testHostScope, testHostVMID, "invalid", 1)},
		{"uppercase VM", "runtime.started", strings.Replace(testHostScope, testHostVMID, strings.ToUpper(testHostVMID), 1)},
		{"explicit null scope", "host.started", `,"vm.id":null,"runtime.id":null`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			record := decodeHostEvidenceTestRecord(
				t,
				hostEvidenceTestRecord(tt.message, "INFO", tt.fields),
			)

			_, err := decodeHostRecord(record)

			if !errors.Is(err, errInvalidHostRecord) {
				t.Fatalf("invalid record scope error = %v", err)
			}
		})
	}
}

func TestDecodeHostRecordRequiredRuntimeScope(t *testing.T) {
	for _, message := range []string{
		"vm.connected",
		"runtime.started",
		"network.ipv4.gateway.enabled",
		"service.started",
		"dns.resolver.configured",
		"flow.closed",
		"metrics.snapshot",
	} {
		t.Run(message, func(t *testing.T) {
			record := decodeHostEvidenceTestRecord(
				t,
				hostEvidenceTestRecord(message, "INFO", ""),
			)

			_, err := decodeHostRecord(record)

			if !errors.Is(err, errInvalidHostRecord) {
				t.Fatalf("missing runtime scope accepted: %v", err)
			}
		})
	}
}

func TestDecodeHostRecordLoggingFailure(t *testing.T) {
	record := decodeHostEvidenceTestRecord(
		t,
		`{"msg":"logging.diagnostics","service.name":"hyperv-connect"}`,
	)

	_, err := decodeHostRecord(record)

	if !errors.Is(err, errHostLoggingFailure) {
		t.Fatalf("logging failure error = %v", err)
	}
}

func TestVisitHostRecordsValid(t *testing.T) {
	snapshot := hostEvidenceTestSnapshot(
		t,
		hostEvidenceTestRecord("host.started", "INFO", ""),
		hostEvidenceTestRecord("vm.connected", "INFO", testHostScope),
		hostEvidenceTestRecord("runtime.started", "INFO", testHostScope),
	)

	count := 0

	identity, err := visitHostRecords(
		snapshot,
		func(record hostRecord) error {
			count++

			if record.instanceID != testHostInstanceID {
				t.Fatal("unexpected instance identity")
			}

			return nil
		},
	)

	if err != nil {
		t.Fatalf("visitHostRecords() failed: %v", err)
	}

	if count != 3 ||
		identity.instanceID != testHostInstanceID ||
		identity.vmID != testHostVMID {
		t.Fatal("complete stream identity was not preserved")
	}
}

func TestVisitHostRecordsMixedIdentity(t *testing.T) {
	for _, identity := range []string{
		testHostInstanceID,
		testHostVMID,
	} {
		t.Run(identity, func(t *testing.T) {
			foreign := strings.Repeat("f", 32)

			snapshot := hostEvidenceTestSnapshot(
				t,
				hostEvidenceTestRecord("vm.connected", "INFO", testHostScope),
				strings.Replace(
					hostEvidenceTestRecord("runtime.started", "INFO", testHostScope),
					identity,
					foreign,
					1,
				),
			)

			result, err := visitHostRecords(
				snapshot,
				func(hostRecord) error { return nil },
			)

			if !errors.Is(err, errMixedHostIdentity) {
				t.Fatalf("mixed identity error = %v", err)
			}

			if result != (hostEvidenceIdentity{}) {
				t.Fatal("mixed stream returned a successful identity")
			}
		})
	}
}

func TestVisitHostRecordsInvalidStream(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		result, err := visitHostRecords(
			evidence.Snapshot{},
			func(hostRecord) error { return nil },
		)

		if !errors.Is(err, errEmptyHostEvidence) {
			t.Fatalf("empty stream error = %v", err)
		}

		if result != (hostEvidenceIdentity{}) {
			t.Fatal("empty stream returned identity")
		}
	})

	t.Run("malformed later record", func(t *testing.T) {
		snapshot := hostEvidenceTestSnapshot(
			t,
			hostEvidenceTestRecord("host.started", "INFO", ""),
			`{"msg":}`,
		)

		result, err := visitHostRecords(
			snapshot,
			func(hostRecord) error { return nil },
		)

		if !errors.Is(err, evidence.ErrInvalidRecord) {
			t.Fatalf("malformed stream error = %v", err)
		}

		if result != (hostEvidenceIdentity{}) {
			t.Fatal("malformed stream returned identity")
		}
	})
}

func TestVisitHostRecordsVisitorFailure(t *testing.T) {
	snapshot := hostEvidenceTestSnapshot(
		t,
		hostEvidenceTestRecord("host.started", "INFO", ""),
	)

	synthetic := errors.New("synthetic host record visitor failure")

	result, err := visitHostRecords(
		snapshot,
		func(hostRecord) error { return synthetic },
	)

	if !errors.Is(err, synthetic) {
		t.Fatalf("visitor error = %v", err)
	}

	if result != (hostEvidenceIdentity{}) {
		t.Fatal("failed visitor returned identity")
	}

	_, err = visitHostRecords(snapshot, nil)

	if !errors.Is(err, errInvalidHostRecord) {
		t.Fatalf("nil visitor error = %v", err)
	}
}
