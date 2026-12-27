package hostevidence

import (
	"errors"
	"slices"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

func TestCompareHostEvidenceEquivalent(t *testing.T) {
	t.Parallel()

	consoleRecords := hostEvidenceTestLifecycleFixture()
	fileRecords := slices.Clone(consoleRecords)

	flowFixtureSetField(
		t,
		fileRecords,
		0,
		"time",
		`"2026-12-23T12:01:00Z"`,
	)

	fileRecords = append(
		fileRecords,
		hostEvidenceTestRecord("host.waiting", "DEBUG", ""),
		hostEvidenceTestRecord("unrelated.event", "INFO", ""),
		hostEvidenceTestRecord("dependency.diagnostic", "WARN", ""),
	)

	slices.Reverse(fileRecords)

	console := hostEvidenceTestSnapshot(t, consoleRecords...)
	file := hostEvidenceTestSnapshot(t, fileRecords...)

	if err := compareHostEvidence(console, file); err != nil {
		t.Fatalf("equivalent logging sinks rejected: %v", err)
	}
}

func TestCompareHostEvidenceMissingEvent(t *testing.T) {
	t.Parallel()

	consoleRecords := hostEvidenceTestLifecycleFixture()
	fileRecords := slices.Clone(consoleRecords)

	index := flowFixtureIndex(
		t, fileRecords, 1, "flow.closed", "protocol", "tcp",
	)

	fileRecords = slices.Delete(fileRecords, index, index+1)

	assertHostSinksMismatched(t, consoleRecords, fileRecords)
}

func TestCompareHostEvidenceDifferentMetric(t *testing.T) {
	t.Parallel()

	consoleRecords := hostEvidenceTestLifecycleFixture()
	fileRecords := slices.Clone(consoleRecords)

	flowFixtureSetMetric(
		t, fileRecords, 1,
		"flow.completed", "tcp", "outcome", "success", 100,
	)

	assertHostSinksMismatched(t, consoleRecords, fileRecords)
}

func TestCompareHostEvidenceDependencyError(t *testing.T) {
	t.Parallel()

	consoleRecords := hostEvidenceTestLifecycleFixture()
	fileRecords := slices.Clone(consoleRecords)

	consoleRecords = append(
		consoleRecords,
		hostEvidenceTestRecord("dependency.diagnostic", "ERROR", ""),
	)

	assertHostSinksMismatched(t, consoleRecords, fileRecords)
}

func TestCompareHostEvidenceMultiplicity(t *testing.T) {
	t.Parallel()

	first := hostEvidenceTestRecord("host.started", "INFO", "")
	second := hostEvidenceTestRecord("host.waiting", "INFO", "")

	t.Run("equivalent multiplicity", func(t *testing.T) {
		console := hostEvidenceTestSnapshot(t, first, second, first)
		file := hostEvidenceTestSnapshot(t, second, first, first)

		if err := compareHostEvidence(console, file); err != nil {
			t.Fatalf("equivalent multiplicity rejected: %v", err)
		}
	})

	t.Run("different multiplicity with equal total count", func(t *testing.T) {
		assertHostSinksMismatched(
			t,
			[]string{first, first, second},
			[]string{first, second, second},
		)
	})
}

func TestCompareHostEvidenceDifferentIdentity(t *testing.T) {
	t.Parallel()

	consoleRecords := hostEvidenceTestLifecycleFixture()
	fileRecords := slices.Clone(consoleRecords)

	for i := range fileRecords {
		flowFixtureSetField(
			t,
			fileRecords,
			i,
			"service.instance.id",
			`"11111111111111111111111111111111"`,
		)
	}

	assertHostSinksMismatched(t, consoleRecords, fileRecords)
}

func TestCompareHostEvidenceNoCriticalRecords(t *testing.T) {
	t.Parallel()

	records := []string{
		hostEvidenceTestRecord("host.waiting", "DEBUG", ""),
		hostEvidenceTestRecord("unrelated.event", "INFO", ""),
	}

	assertHostSinksMismatched(t, records, records)
}

func TestCompareHostEvidenceInvalidStream(t *testing.T) {
	t.Parallel()

	valid := hostEvidenceTestSnapshot(
		t, hostEvidenceTestLifecycleFixture()...,
	)

	tests := []struct {
		name    string
		console evidence.Snapshot
		file    evidence.Snapshot
	}{
		{
			name: "empty console",
			file: valid,
		},
		{
			name:    "empty file",
			console: valid,
		},
		{
			name:    "malformed file",
			console: valid,
			file:    hostEvidenceTestSnapshot(t, `{"invalid":}`),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := compareHostEvidence(tt.console, tt.file); err == nil {
				t.Fatal("invalid logging sink accepted")
			}
		})
	}
}

func TestIsCriticalHostRecord(t *testing.T) {
	t.Parallel()

	tests := []struct {
		message string
		level   string
		want    bool
	}{
		{"host.started", "INFO", true},
		{"vm.connected", "INFO", true},
		{"runtime.started", "INFO", true},
		{"network.ipv4.gateway.enabled", "INFO", true},
		{"service.started", "INFO", true},
		{"dns.resolver.configured", "INFO", true},
		{"flow.closed", "INFO", true},
		{"metrics.snapshot", "INFO", true},
		{"runtime.transport.ended", "WARN", true},
		{"dependency.diagnostic", "ERROR", true},

		{"host.started", "DEBUG", false},
		{"dependency.diagnostic", "WARN", false},
		{"dependency.diagnostic", "INFO", false},
		{"unrelated.event", "INFO", false},
		{"Host.started", "INFO", false},
		{"hostile.event", "INFO", false},
		{"runtime", "INFO", false},
	}

	for _, tt := range tests {
		t.Run(tt.message+"/"+tt.level, func(t *testing.T) {
			record := hostRecord{
				message: tt.message,
				level:   tt.level,
			}

			if got := isCriticalHostRecord(record); got != tt.want {
				t.Fatalf("critical = %t, want %t", got, tt.want)
			}
		})
	}
}

func assertHostSinksMismatched(
	t *testing.T,
	consoleRecords []string,
	fileRecords []string,
) {
	t.Helper()

	console := hostEvidenceTestSnapshot(t, consoleRecords...)
	file := hostEvidenceTestSnapshot(t, fileRecords...)

	err := compareHostEvidence(console, file)
	if !errors.Is(err, errMismatchedHostEvidence) {
		t.Fatalf("compareHostEvidence() error = %v, want %v",
			err, errMismatchedHostEvidence)
	}
}
