package host

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func TestHostOfflineContextBoundaryPortableNames(t *testing.T) {
	for _, name := range []string{
		"",
		"..",
		"../console.log",
		`folder\console.log`,
		"CON",
		"NUL.log",
		"COM1.jsonl",
		"console.log.",
		"console log",
		"host-regression.tap",
		"HOST-ACCEPTANCE.TAP",
		"HOST-QUALIFICATION.JSON",
		"HOST-ACCEPTANCE.LOG.EXIT.JSON",
	} {
		t.Run(name, func(t *testing.T) {
			value := hostOfflineContextTestValue(profile.ModeStandard)
			value.fileLog = name

			content, err := encodeHostOfflineContext(value)

			if len(content) != 0 ||
				!errors.Is(err, errInvalidHostOfflineContext) {
				t.Fatalf("invalid filename accepted: %q, %v", name, err)
			}
		})
	}
}

func TestHostOfflineContextBoundaryCustomNames(t *testing.T) {
	value := hostOfflineContextTestValue(profile.ModeCapacity)
	value.consoleLog = "capacity-console-2026.log"
	value.fileLog = "capacity-managed-2026.jsonl"

	content, err := encodeHostOfflineContext(value)
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := readHostOfflineContext(
		writeHostOfflineContextTestFile(t, string(content)),
	)

	if err != nil || decoded != value {
		t.Fatalf("custom destinations lost: %+v, %v", decoded, err)
	}
}

func TestHostOfflineContextBoundaryUTCNormalization(t *testing.T) {
	expected := hostOfflineContextTestValue(profile.ModeCapacity)
	value := expected
	location := time.FixedZone("test-offset", 3600)

	value.shutdown.BaselineTime = value.shutdown.BaselineTime.In(location)
	value.shutdown.ReadinessAcceptedAt = value.shutdown.ReadinessAcceptedAt.In(location)
	value.shutdown.ActiveTime = value.shutdown.ActiveTime.In(location)
	value.capacity.timestamp = value.capacity.timestamp.In(location)

	content, err := encodeHostOfflineContext(value)
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := readHostOfflineContext(
		writeHostOfflineContextTestFile(t, string(content)),
	)

	if err != nil || decoded != expected {
		t.Fatalf("UTC normalization changed observations: %+v, %v", decoded, err)
	}
}

func TestHostOfflineContextBoundaryCapacityCounters(t *testing.T) {
	value := hostOfflineContextTestValue(profile.ModeCapacity)

	value.capacity.counters.tcpRequests = maxHostFlowCounter
	value.capacity.counters.udpRequests = maxHostFlowCounter

	content, err := encodeHostOfflineContext(value)
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := readHostOfflineContext(
		writeHostOfflineContextTestFile(t, string(content)),
	)

	if err != nil || decoded != value {
		t.Fatalf("upper counter boundary rejected: %+v, %v", decoded, err)
	}

	value.capacity.counters.tcpRequests++

	content, err = encodeHostOfflineContext(value)

	if len(content) != 0 ||
		!errors.Is(err, errInvalidHostOfflineContext) {
		t.Fatalf("capacity counter overflow accepted: %v", err)
	}
}

func TestHostOfflineContextBoundaryCapacityTime(t *testing.T) {
	value := hostOfflineContextTestValue(profile.ModeCapacity)
	value.capacity.timestamp = value.shutdown.BaselineTime

	content, err := encodeHostOfflineContext(value)

	if len(content) != 0 ||
		!errors.Is(err, errInvalidHostOfflineContext) {
		t.Fatalf("invalid capacity observation time accepted: %v", err)
	}
}

func TestHostOfflineContextBoundaryInvalidFields(t *testing.T) {
	standard := hostOfflineContextTestStandardJSON
	capacity := hostOfflineContextTestJSON(profile.ModeCapacity)

	tests := []struct {
		name    string
		content string
	}{
		{
			"uppercase digest",
			strings.Replace(
				standard,
				strings.Repeat("b", 64),
				strings.Repeat("B", 64),
				1,
			),
		},
		{
			"short digest",
			strings.Replace(standard, strings.Repeat("b", 64), "ab", 1),
		},
		{
			"invalid digest",
			strings.Replace(
				standard,
				strings.Repeat("b", 64),
				strings.Repeat("g", 64),
				1,
			),
		},
		{
			"noncanonical time",
			strings.Replace(
				standard,
				"2026-12-29T12:01:00Z",
				"2026-12-29T13:01:00+01:00",
				1,
			),
		},
		{
			"missing zero capacity field",
			strings.Replace(
				capacity,
				`"tcpActive": 0,`,
				"",
				1,
			),
		},
		{
			"renamed zero capacity field",
			strings.Replace(
				capacity,
				`"tcpActive": 0`,
				`"unknown": 0`,
				1,
			),
		},
		{
			"null capacity counter",
			strings.Replace(
				capacity,
				`"tcpRejected": 0`,
				`"tcpRejected": null`,
				1,
			),
		},
		{
			"invalid receipt",
			strings.Replace(standard, "HVC1 SHUTDOWN-READY", "HVC2 SHUTDOWN-READY", 1),
		},
		{
			"invalid filename type",
			strings.Replace(
				standard,
				`"fileLog": "host-managed.jsonl"`,
				`"fileLog": null`,
				1,
			),
		},
		{
			"invalid shutdown object",
			strings.Replace(
				standard,
				`"shutdown": {`,
				`"unexpected": {`,
				1,
			),
		},
		{
			"unknown mode",
			strings.Replace(
				standard,
				`"mode": "standard"`,
				`"mode": "unknown"`,
				1,
			),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value, err := readHostOfflineContext(
				writeHostOfflineContextTestFile(t, tt.content),
			)

			if value != (hostOfflineContext{}) ||
				!errors.Is(err, errInvalidHostOfflineContext) {
				t.Fatalf("invalid field accepted: %+v, %v", value, err)
			}
		})
	}
}

func TestHostOfflineContextBoundaryOversized(t *testing.T) {
	path := writeHostOfflineContextTestFile(
		t, strings.Repeat(" ", 8193)+"{}\n",
	)

	value, err := readHostOfflineContext(path)

	if value != (hostOfflineContext{}) ||
		!errors.Is(err, evidence.ErrInvalidSnapshotSize) {
		t.Fatalf("oversized context accepted: %+v, %v", value, err)
	}
}

func TestHostOfflineContextBoundaryInvalidPublication(t *testing.T) {
	directory := t.TempDir()
	value := hostOfflineContextTestValue(profile.ModeStandard)

	if err := publishHostOfflineContext(
		directory+string(os.PathSeparator)+".",
		value,
	); !errors.Is(err, errInvalidHostOfflineContext) {
		t.Fatalf("ambiguous destination accepted: %v", err)
	}

	if err := publishHostOfflineContext(
		directory,
		hostOfflineContext{},
	); !errors.Is(err, errInvalidHostOfflineContext) {
		t.Fatalf("invalid context published: %v", err)
	}

	entries, err := os.ReadDir(filepath.Clean(directory))

	if err != nil || len(entries) != 0 {
		t.Fatalf("failed publication left residue: %v, %v", entries, err)
	}
}
