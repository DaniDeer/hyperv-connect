package host

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/hostevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/reportfile"
)

const hostOfflineContextTestRunID = "0123456789abcdef0123456789abcdef"

const hostOfflineContextTestConsoleDigest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

const hostOfflineContextTestInstance = "11111111111111111111111111111111"

const hostOfflineContextTestVM = "22222222222222222222222222222222"

const hostOfflineContextTestStandardJSON = `{
  "schemaVersion": 1,
  "mode": "standard",
  "consoleLog": "host-acceptance.log",
  "fileLog": "host-managed.jsonl",
  "fileSHA256": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
  "ready": "HVC1 SHUTDOWN-READY 0123456789abcdef0123456789abcdef 1 1 30 46",
  "stopped": "HVC1 HOST-STOPPED 0123456789abcdef0123456789abcdef aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "accepted": "HVC1 GUEST-ACCEPTED 0123456789abcdef0123456789abcdef aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa 3 3 90 138",
  "shutdown": {
    "instanceID": "11111111111111111111111111111111",
    "vmID": "22222222222222222222222222222222",
    "runtimeID": 2,
    "baselineTime": "2026-12-29T12:01:00Z",
    "readinessAcceptedAt": "2026-12-29T12:01:01Z",
    "activeTime": "2026-12-29T12:01:02Z",
    "tcpRequests": 2,
    "udpRequests": 1
  }
}
`

func hostOfflineContextTestJSON(mode profile.Mode) string {
	if mode == profile.ModeStandard {
		return hostOfflineContextTestStandardJSON
	}

	content := strings.Replace(
		hostOfflineContextTestStandardJSON,
		`"mode": "standard"`,
		`"mode": "capacity"`,
		1,
	)

	return strings.TrimSuffix(content, "}\n") + `,
  "capacity": {
    "instanceID": "11111111111111111111111111111111",
    "vmID": "22222222222222222222222222222222",
    "runtimeID": 1,
    "timestamp": "2026-12-29T12:00:10Z",
    "tcpActive": 0,
    "udpActive": 1,
    "tcpRequests": 4,
    "udpRequests": 5,
    "tcpRejected": 0,
    "udpRejected": 0
  }
}
`
}

func hostOfflineContextTestValue(mode profile.Mode) hostOfflineContext {
	baseline := time.Date(
		2026, 12, 29, 12, 1, 0, 0, time.UTC,
	)

	var fileDigest [sha256.Size]byte

	for index := range fileDigest {
		fileDigest[index] = 0xbb
	}

	value := hostOfflineContext{
		mode:       mode,
		consoleLog: "host-acceptance.log",
		fileLog:    "host-managed.jsonl",
		fileDigest: fileDigest,

		ready: receipt.Receipt{
			Kind:  receipt.ShutdownReady,
			RunID: hostOfflineContextTestRunID,
			Counters: receipt.Counters{
				SentDatagrams:     1,
				ReceivedDatagrams: 1,
				SentBytes:         30,
				ReceivedBytes:     46,
			},
		},

		stopped: receipt.Receipt{
			Kind:          receipt.HostStopped,
			RunID:         hostOfflineContextTestRunID,
			ConsoleSHA256: hostOfflineContextTestConsoleDigest,
		},

		accepted: receipt.Receipt{
			Kind:          receipt.GuestAccepted,
			RunID:         hostOfflineContextTestRunID,
			ConsoleSHA256: hostOfflineContextTestConsoleDigest,
			Counters: receipt.Counters{
				SentDatagrams:     3,
				ReceivedDatagrams: 3,
				SentBytes:         90,
				ReceivedBytes:     138,
			},
		},

		shutdown: hostevidence.ShutdownExpectation{
			InstanceID:          hostOfflineContextTestInstance,
			VMID:                hostOfflineContextTestVM,
			RuntimeID:           2,
			BaselineTime:        baseline,
			ReadinessAcceptedAt: baseline.Add(time.Second),
			ActiveTime:          baseline.Add(2 * time.Second),
			TCPRequests:         2,
			UDPRequests:         1,
		},
	}

	if mode == profile.ModeCapacity {
		value.capacity = hostCapacityBaseline{
			instanceID: hostOfflineContextTestInstance,
			vmID:       hostOfflineContextTestVM,
			runtimeID:  1,
			timestamp:  baseline.Add(-50 * time.Second),
			counters: hostCapacityCounters{
				udpActive:   1,
				tcpRequests: 4,
				udpRequests: 5,
			},
		}
	}

	return value
}

func writeHostOfflineContextTestFile(
	t *testing.T,
	content string,
) string {
	t.Helper()

	path := filepath.Join(
		t.TempDir(),
		"host-qualification.json",
	)

	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestHostOfflineContextReadValid(t *testing.T) {
	for _, mode := range []profile.Mode{
		profile.ModeStandard,
		profile.ModeCapacity,
	} {
		t.Run(string(mode), func(t *testing.T) {
			path := writeHostOfflineContextTestFile(
				t, hostOfflineContextTestJSON(mode),
			)

			value, err := readHostOfflineContext(path)

			if err != nil || value != hostOfflineContextTestValue(mode) {
				t.Fatalf("context = %+v, err = %v", value, err)
			}
		})
	}
}

func TestHostOfflineContextEncoding(t *testing.T) {
	for _, mode := range []profile.Mode{
		profile.ModeStandard,
		profile.ModeCapacity,
	} {
		t.Run(string(mode), func(t *testing.T) {
			expected := hostOfflineContextTestValue(mode)

			content, err := encodeHostOfflineContext(expected)
			if err != nil || len(content) == 0 {
				t.Fatalf("encoding failed: %v", err)
			}

			path := writeHostOfflineContextTestFile(
				t, string(content),
			)

			record, err := evidence.ReadFinalRecord(path, 8192)
			if err != nil {
				t.Fatal(err)
			}

			version, ok := record.Uint64("schemaVersion")
			if !ok || version != 1 {
				t.Fatal("invalid context schema version")
			}

			if record.Has("capacity") != (mode == profile.ModeCapacity) {
				t.Fatal("incorrect mode-specific capacity field")
			}

			value, err := readHostOfflineContext(path)

			if err != nil || value != expected {
				t.Fatalf("encoded context = %+v, err = %v", value, err)
			}
		})
	}
}

func TestHostOfflineContextInvalidValues(t *testing.T) {
	standard := hostOfflineContextTestValue(profile.ModeStandard)
	capacity := hostOfflineContextTestValue(profile.ModeCapacity)

	invalidMode := standard
	invalidMode.mode = profile.Mode("unknown")

	missingCapacity := capacity
	missingCapacity.capacity = hostCapacityBaseline{}

	unexpectedCapacity := standard
	unexpectedCapacity.capacity = capacity.capacity

	invalidTime := standard
	invalidTime.shutdown.ReadinessAcceptedAt = invalidTime.shutdown.ActiveTime

	invalidRuntime := standard
	invalidRuntime.shutdown.RuntimeID = 1

	invalidRun := standard
	invalidRun.accepted.RunID = strings.Repeat("3", 32)

	invalidDigest := standard
	invalidDigest.accepted.ConsoleSHA256 = strings.Repeat("c", 64)

	invalidCounter := standard
	invalidCounter.accepted.Counters.ReceivedBytes = 1

	invalidName := standard
	invalidName.consoleLog = "../host.log"

	collision := standard
	collision.fileLog = "HOST-ACCEPTANCE.LOG"

	contextCollision := standard
	contextCollision.fileLog = hostOfflineContextFilename

	foreignCapacity := capacity
	foreignCapacity.capacity.vmID = strings.Repeat("3", 32)

	for _, value := range []hostOfflineContext{
		{},
		invalidMode,
		missingCapacity,
		unexpectedCapacity,
		invalidTime,
		invalidRuntime,
		invalidRun,
		invalidDigest,
		invalidCounter,
		invalidName,
		collision,
		contextCollision,
		foreignCapacity,
	} {
		content, err := encodeHostOfflineContext(value)

		if len(content) != 0 ||
			!errors.Is(err, errInvalidHostOfflineContext) {
			t.Fatalf("invalid context encoded: %+v, err = %v", value, err)
		}
	}
}

func TestHostOfflineContextInvalidRecords(t *testing.T) {
	valid := hostOfflineContextTestStandardJSON

	tests := []struct {
		name    string
		content string
	}{
		{
			"schema version",
			strings.Replace(valid, `"schemaVersion": 1`, `"schemaVersion": 2`, 1),
		},
		{
			"unknown field",
			strings.Replace(valid, `"schemaVersion": 1`, `"schemaVersion": 1, "unexpected": true`, 1),
		},
		{
			"duplicate field",
			strings.Replace(valid, `"schemaVersion": 1`, `"schemaVersion": 1, "schemaVersion": 1`, 1),
		},
		{
			"missing capacity",
			strings.Replace(valid, `"mode": "standard"`, `"mode": "capacity"`, 1),
		},
		{
			"unexpected capacity",
			strings.Replace(
				hostOfflineContextTestJSON(profile.ModeCapacity),
				`"mode": "capacity"`,
				`"mode": "standard"`,
				1,
			),
		},
		{
			"invalid shutdown runtime",
			strings.Replace(valid, `"runtimeID": 2`, `"runtimeID": 3`, 1),
		},
		{
			"unknown shutdown field",
			strings.Replace(valid, `"runtimeID": 2`, `"runtimeID": 2, "unexpected": 0`, 1),
		},
		{
			"noninteger counter",
			strings.Replace(valid, `"tcpRequests": 2`, `"tcpRequests": 2.0`, 1),
		},
		{
			"foreign completion",
			strings.Replace(
				valid,
				"GUEST-ACCEPTED "+hostOfflineContextTestRunID,
				"GUEST-ACCEPTED "+strings.Repeat("3", 32),
				1,
			),
		},
		{
			"truncated",
			strings.TrimSuffix(valid, "}\n"),
		},
		{
			"additional object",
			valid + "{}\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value, err := readHostOfflineContext(
				writeHostOfflineContextTestFile(t, tt.content),
			)

			if value != (hostOfflineContext{}) || err == nil {
				t.Fatalf("invalid context accepted: %+v, err = %v", value, err)
			}
		})
	}
}

func TestHostOfflineContextUnavailable(t *testing.T) {
	value, err := readHostOfflineContext(
		filepath.Join(t.TempDir(), "missing.json"),
	)

	if value != (hostOfflineContext{}) ||
		!errors.Is(err, evidence.ErrEvidenceUnavailable) {
		t.Fatalf("missing context accepted: %+v, err = %v", value, err)
	}
}

func TestHostOfflineContextPublication(t *testing.T) {
	directory := t.TempDir()
	expected := hostOfflineContextTestValue(profile.ModeCapacity)

	if err := publishHostOfflineContext(directory, expected); err != nil {
		t.Fatalf("context publication failed: %v", err)
	}

	path := filepath.Join(directory, "host-qualification.json")

	value, err := readHostOfflineContext(path)

	if err != nil || value != expected {
		t.Fatalf("published context = %+v, err = %v", value, err)
	}

	changed := expected
	changed.fileDigest[0] ^= 1

	if err := publishHostOfflineContext(directory, changed); !errors.Is(
		err, reportfile.ErrExists,
	) {
		t.Fatalf("context replacement not rejected: %v", err)
	}

	value, err = readHostOfflineContext(path)

	if err != nil || value != expected {
		t.Fatalf("original context not preserved: %+v, %v", value, err)
	}
}
