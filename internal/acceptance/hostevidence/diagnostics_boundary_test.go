package hostevidence

import (
	"errors"
	"testing"
)

func TestEvaluateHostDiagnosticsShutdownCancellation(t *testing.T) {
	records := hostEvidenceTestLifecycleFixture()

	index := hostLifecycleTestIndex(
		t, records, 2, "runtime.transport.ended", "",
	)

	records[index] = hostEvidenceTestRuntimeRecord(
		2,
		"runtime.transport.ended",
		`,"outcome":"interrupted","reason":"shutdown_cancelled"`,
	)

	records = insertHostEvidenceTestRecord(
		records,
		index,
		hostEvidenceTestDiagnostic("transport_closed", 0),
	)

	err := evaluateHostDiagnostics(
		hostEvidenceTestSnapshot(t, records...),
	)

	if err != nil {
		t.Fatalf("correlated shutdown cancellation rejected: %v", err)
	}
}

func TestEvaluateHostDiagnosticsCompletedTransport(t *testing.T) {
	records := hostEvidenceTestLifecycleFixture()

	index := hostLifecycleTestIndex(
		t, records, 2, "runtime.transport.ended", "",
	)

	records[index] = hostEvidenceTestRuntimeRecord(
		2,
		"runtime.transport.ended",
		`,"outcome":"completed","reason":"completed"`,
	)

	records = insertHostEvidenceTestRecord(
		records,
		index,
		hostEvidenceTestDiagnostic("transport_closed", 0),
	)

	err := evaluateHostDiagnostics(
		hostEvidenceTestSnapshot(t, records...),
	)

	if !errors.Is(err, errUnexpectedHostFailure) {
		t.Fatalf("completed transport incorrectly correlated: %v", err)
	}
}

func TestEvaluateHostDiagnosticsDuplicateEstablishment(t *testing.T) {
	records := hostEvidenceTestLifecycleFixture()

	index := hostLifecycleTestIndex(
		t, records, 1, "runtime.transport.established", "",
	)

	records = insertHostEvidenceTestRecord(
		records,
		index,
		records[index],
	)

	err := evaluateHostDiagnostics(
		hostEvidenceTestSnapshot(t, records...),
	)

	if !errors.Is(err, errInvalidHostTransportEvidence) {
		t.Fatalf("ambiguous transport establishment error = %v", err)
	}
}

func TestEvaluateHostDiagnosticsForeignTransportEnd(t *testing.T) {
	records := hostEvidenceTestLifecycleFixture()

	index := hostLifecycleTestIndex(
		t, records, 1, "runtime.transport.ended", "",
	)

	records[index] = hostEvidenceTestRuntimeRecord(
		2,
		"runtime.transport.ended",
		`,"outcome":"interrupted","reason":"peer_eof"`,
	)

	err := evaluateHostDiagnostics(
		hostEvidenceTestSnapshot(t, records...),
	)

	if !errors.Is(err, errInvalidHostTransportEvidence) {
		t.Fatalf("foreign transport termination error = %v", err)
	}
}

func TestEvaluateHostDiagnosticsRepeatedCorrelatedErrors(t *testing.T) {
	records := hostEvidenceTestLifecycleFixture()

	index := hostLifecycleTestIndex(
		t, records, 1, "runtime.transport.ended", "",
	)

	for i := 0; i < 3; i++ {
		records = insertHostEvidenceTestRecord(
			records,
			index,
			hostEvidenceTestDiagnostic("transport_eof", 0),
		)
	}

	if err := evaluateHostDiagnostics(
		hostEvidenceTestSnapshot(t, records...),
	); err != nil {
		t.Fatalf("individually correlated diagnostics rejected: %v", err)
	}
}

func TestEvaluateHostDiagnosticsNonErrorRecord(t *testing.T) {
	records := hostEvidenceTestLifecycleFixture()

	index := hostLifecycleTestIndex(
		t, records, 1, "runtime.transport.ended", "",
	)

	records = insertHostEvidenceTestRecord(
		records,
		index,
		hostEvidenceTestRecord(
			"dependency.diagnostic",
			"WARN",
			`,"dependency":"other","diagnostic.category":"other"`,
		),
	)

	if err := evaluateHostDiagnostics(
		hostEvidenceTestSnapshot(t, records...),
	); err != nil {
		t.Fatalf("non-error diagnostic rejected: %v", err)
	}
}
