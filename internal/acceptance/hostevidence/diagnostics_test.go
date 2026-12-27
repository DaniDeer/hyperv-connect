package hostevidence

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func hostEvidenceTestDiagnostic(category string, offset time.Duration) string {
	record := hostEvidenceTestRecord(
		"dependency.diagnostic",
		"ERROR",
		fmt.Sprintf(
			`,"dependency":"gvisor-tap-vsock","diagnostic.category":%q,"suppressed_total":0`,
			category,
		),
	)

	stamp := time.Date(
		2026, 12, 23, 12, 0, 0, 123456789, time.UTC,
	).Add(offset)

	return strings.Replace(
		record,
		"2026-12-23T12:00:00.123456789Z",
		stamp.Format(time.RFC3339Nano),
		1,
	)
}

func insertHostEvidenceTestRecord(
	records []string,
	index int,
	record string,
) []string {
	result := append([]string(nil), records[:index]...)
	result = append(result, record)

	return append(result, records[index:]...)
}

func TestEvaluateHostDiagnosticsValid(t *testing.T) {
	if err := evaluateHostDiagnostics(
		hostEvidenceTestSnapshot(
			t,
			hostEvidenceTestLifecycleFixture()...,
		),
	); err != nil {
		t.Fatalf("healthy completed host evidence rejected: %v", err)
	}
}

func TestEvaluateHostDiagnosticsCorrelated(t *testing.T) {
	tests := []struct {
		name      string
		runtimeID uint64
		category  string
		offset    time.Duration
		after     bool
	}{
		{
			"peer EOF before end",
			1, "transport_eof", -time.Second, false,
		},
		{
			"peer EOF after end",
			1, "transport_eof", time.Second, true,
		},
		{
			"shutdown closure before end",
			2, "transport_closed", -time.Millisecond, false,
		},
		{
			"shutdown closure after end",
			2, "transport_closed", time.Millisecond, true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			records := hostEvidenceTestLifecycleFixture()

			index := hostLifecycleTestIndex(
				t, records, tt.runtimeID, "runtime.transport.ended", "",
			)

			if tt.after {
				index++
			}

			records = insertHostEvidenceTestRecord(
				records,
				index,
				hostEvidenceTestDiagnostic(tt.category, tt.offset),
			)

			err := evaluateHostDiagnostics(
				hostEvidenceTestSnapshot(t, records...),
			)

			if err != nil {
				t.Fatalf("valid correlated diagnostic rejected: %v", err)
			}
		})
	}
}

func TestEvaluateHostDiagnosticsLifecycleFailures(t *testing.T) {
	tests := []struct {
		message   string
		runtimeID uint64
	}{
		{"host.failed", 0},
		{"runtime.initialization.failed", 1},
		{"runtime.shutdown.failed", 1},
		{"runtime.shutdown.step.failed", 1},
		{"runtime.telemetry.shutdown.failed", 1},
		{"service.failed", 1},
		{"service.shutdown.failed", 1},
		{"metrics.worker.failed", 1},
		{"metrics.collection.failed", 1},
	}

	for _, tt := range tests {
		t.Run(tt.message, func(t *testing.T) {
			records := hostEvidenceTestLifecycleFixture()

			index := hostLifecycleTestIndex(
				t, records, 1, "runtime.transport.ended", "",
			)

			var failure string

			if tt.runtimeID == 0 {
				failure = hostEvidenceTestRecord(tt.message, "INFO", "")
			} else {
				failure = hostEvidenceTestRuntimeRecord(
					tt.runtimeID, tt.message, "",
				)
			}

			records = insertHostEvidenceTestRecord(
				records, index, failure,
			)

			err := evaluateHostDiagnostics(
				hostEvidenceTestSnapshot(t, records...),
			)

			if !errors.Is(err, errUnexpectedHostFailure) {
				t.Fatalf("lifecycle failure error = %v", err)
			}
		})
	}
}

func TestEvaluateHostDiagnosticsLoggingFailure(t *testing.T) {
	records := hostEvidenceTestLifecycleFixture()

	records = append(
		records,
		`{"msg":"logging.diagnostics","service.name":"hyperv-connect"}`,
	)

	err := evaluateHostDiagnostics(
		hostEvidenceTestSnapshot(t, records...),
	)

	if !errors.Is(err, errHostLoggingFailure) {
		t.Fatalf("logging failure error = %v", err)
	}
}

func TestEvaluateHostDiagnosticsInvalidCorrelation(t *testing.T) {
	tests := []struct {
		name       string
		diagnostic string
	}{
		{
			"too early",
			hostEvidenceTestDiagnostic(
				"transport_eof",
				-time.Second-time.Nanosecond,
			),
		},
		{
			"too late",
			hostEvidenceTestDiagnostic(
				"transport_eof",
				time.Second+time.Nanosecond,
			),
		},
		{
			"wrong dependency",
			strings.Replace(
				hostEvidenceTestDiagnostic("transport_eof", 0),
				"gvisor-tap-vsock",
				"unrelated-dependency",
				1,
			),
		},
		{
			"unknown category",
			hostEvidenceTestDiagnostic("unrelated_error", 0),
		},
		{
			"wrong category",
			hostEvidenceTestDiagnostic("transport_closed", 0),
		},
		{
			"suppressed diagnostics",
			strings.Replace(
				hostEvidenceTestDiagnostic("transport_eof", 0),
				`"suppressed_total":0`,
				`"suppressed_total":1`,
				1,
			),
		},
		{
			"missing suppression counter",
			strings.Replace(
				hostEvidenceTestDiagnostic("transport_eof", 0),
				`"suppressed_total":0`,
				`"other":0`,
				1,
			),
		},
		{
			"invalid suppression counter",
			strings.Replace(
				hostEvidenceTestDiagnostic("transport_eof", 0),
				`"suppressed_total":0`,
				`"suppressed_total":"0"`,
				1,
			),
		},
		{
			"runtime scoped dependency diagnostic",
			hostEvidenceTestRecord(
				"dependency.diagnostic",
				"ERROR",
				testHostScope+
					`,"dependency":"gvisor-tap-vsock","diagnostic.category":"transport_eof","suppressed_total":0`,
			),
		},
		{
			"unrelated error",
			hostEvidenceTestRecord(
				"additional.event",
				"ERROR",
				`,"detail":"private-diagnostic-canary"`,
			),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			records := hostEvidenceTestLifecycleFixture()

			index := hostLifecycleTestIndex(
				t, records, 1, "runtime.transport.ended", "",
			)

			records = insertHostEvidenceTestRecord(
				records, index, tt.diagnostic,
			)

			err := evaluateHostDiagnostics(
				hostEvidenceTestSnapshot(t, records...),
			)

			if !errors.Is(err, errUnexpectedHostFailure) {
				t.Fatalf("invalid diagnostic error = %v", err)
			}

			if strings.Contains(err.Error(), "private-diagnostic-canary") {
				t.Fatal("sensitive diagnostic content exposed")
			}
		})
	}
}

func TestEvaluateHostDiagnosticsRuntimeCorrelation(t *testing.T) {
	tests := []struct {
		name      string
		runtimeID uint64
		message   string
		category  string
		after     bool
	}{
		{
			"before any established runtime",
			1, "runtime.transport.established", "transport_eof", false,
		},
		{
			"old runtime after replacement",
			2, "runtime.transport.established", "transport_eof", true,
		},
		{
			"shutdown diagnostic before shutdown request",
			0, "host.shutdown.requested", "transport_closed", false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			records := hostEvidenceTestLifecycleFixture()

			index := hostLifecycleTestIndex(
				t, records, tt.runtimeID, tt.message, "",
			)

			if tt.after {
				index++
			}

			records = insertHostEvidenceTestRecord(
				records,
				index,
				hostEvidenceTestDiagnostic(tt.category, 0),
			)

			err := evaluateHostDiagnostics(
				hostEvidenceTestSnapshot(t, records...),
			)

			if !errors.Is(err, errUnexpectedHostFailure) {
				t.Fatalf("incorrect runtime correlation error = %v", err)
			}
		})
	}
}

func TestEvaluateHostDiagnosticsMissingTransportEnd(t *testing.T) {
	records := hostEvidenceTestLifecycleFixture()

	index := hostLifecycleTestIndex(
		t, records, 1, "runtime.transport.ended", "",
	)

	records[index] = hostEvidenceTestDiagnostic("transport_eof", 0)

	err := evaluateHostDiagnostics(
		hostEvidenceTestSnapshot(t, records...),
	)

	if !errors.Is(err, errUnexpectedHostFailure) {
		t.Fatalf("missing transport correlation error = %v", err)
	}
}

func TestEvaluateHostDiagnosticsWrongTransportLevel(t *testing.T) {
	records := hostEvidenceTestLifecycleFixture()

	index := hostLifecycleTestIndex(
		t, records, 1, "runtime.transport.ended", "",
	)

	records[index] = strings.Replace(
		records[index],
		`"level":"INFO"`,
		`"level":"WARN"`,
		1,
	)

	records = insertHostEvidenceTestRecord(
		records,
		index,
		hostEvidenceTestDiagnostic("transport_eof", 0),
	)

	err := evaluateHostDiagnostics(
		hostEvidenceTestSnapshot(t, records...),
	)

	if !errors.Is(err, errUnexpectedHostFailure) {
		t.Fatalf("incorrect transport event level error = %v", err)
	}
}

func TestEvaluateHostDiagnosticsInvalidTransportEvidence(t *testing.T) {
	tests := []struct {
		name   string
		fields string
	}{
		{
			"unknown reason",
			`,"outcome":"interrupted","reason":"unknown"`,
		},
		{
			"inconsistent outcome",
			`,"outcome":"completed","reason":"peer_eof"`,
		},
		{
			"premature shutdown closure",
			`,"outcome":"interrupted","reason":"shutdown_closed"`,
		},
		{
			"premature shutdown cancellation",
			`,"outcome":"interrupted","reason":"shutdown_cancelled"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			records := hostEvidenceTestLifecycleFixture()

			index := hostLifecycleTestIndex(
				t, records, 1, "runtime.transport.ended", "",
			)

			records[index] = hostEvidenceTestRuntimeRecord(
				1, "runtime.transport.ended", tt.fields,
			)

			err := evaluateHostDiagnostics(
				hostEvidenceTestSnapshot(t, records...),
			)

			if !errors.Is(err, errInvalidHostTransportEvidence) {
				t.Fatalf("invalid transport evidence error = %v", err)
			}
		})
	}
}

func TestEvaluateHostDiagnosticsAmbiguousTransportEnd(t *testing.T) {
	records := hostEvidenceTestLifecycleFixture()

	index := hostLifecycleTestIndex(
		t, records, 1, "runtime.transport.ended", "",
	)

	records = insertHostEvidenceTestRecord(
		records,
		index,
		records[index],
	)

	records = insertHostEvidenceTestRecord(
		records,
		index,
		hostEvidenceTestDiagnostic("transport_eof", 0),
	)

	err := evaluateHostDiagnostics(
		hostEvidenceTestSnapshot(t, records...),
	)

	if !errors.Is(err, errInvalidHostTransportEvidence) {
		t.Fatalf("ambiguous transport evidence error = %v", err)
	}
}
