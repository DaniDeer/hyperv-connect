package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/DaniDeer/go-logx/logx"
)

func TestLoggingDiagnosticsClean(t *testing.T) {
	snapshot := logx.DiagnosticSnapshot{
		Console: logx.ConsoleDiagnostics{
			Enabled: true,
		},
		File: logx.FileDiagnostics{
			Enabled: true,
		},
	}

	report := newLoggingDiagnosticReport(snapshot, false)

	var output bytes.Buffer

	if report.hasObservedFailures() {
		t.Error("unexpected historical logging failures")
	}

	if err := report.emit(&output); err != nil {
		t.Fatal(err)
	}

	if output.Len() != 0 {
		t.Error("clean logging lifecycle must not emit a failure report")
	}
}

func TestLoggingDiagnosticsIndependentHistories(t *testing.T) {
	sensitiveErr := errors.New("sensitive-diagnostic-detail")

	snapshot := logx.DiagnosticSnapshot{
		Console: logx.ConsoleDiagnostics{
			Enabled: true,
			Delivery: logx.FailureHistory{
				Count: math.MaxUint64,
				First: sensitiveErr,
				Last:  sensitiveErr,
			},
		},
		File: logx.FileDiagnostics{
			Enabled: true,
			Delivery: logx.FailureHistory{
				Count: 2,
				First: sensitiveErr,
				Last:  sensitiveErr,
			},
			BufferedDelivery: logx.FailureHistory{
				Count: 3,
				First: sensitiveErr,
				Last:  sensitiveErr,
			},
			Maintenance: logx.FailureHistory{
				Count: 4,
				First: sensitiveErr,
				Last:  sensitiveErr,
			},
		},
	}

	report := newLoggingDiagnosticReport(snapshot, true)

	if !report.hasObservedFailures() {
		t.Fatal("expected historical failures")
	}

	if report.ConsoleDelivery != math.MaxUint64 ||
		report.FileDelivery != 2 ||
		report.FileBufferedDelivery != 3 ||
		report.FileMaintenance != 4 {
		t.Fatal("independent diagnostic histories not preserved")
	}

	var output bytes.Buffer

	if err := report.emit(&output); err != nil {
		t.Fatal(err)
	}

	var decoded loggingDiagnosticReport

	if err := json.Unmarshal(output.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}

	if decoded != report {
		t.Error("diagnostic report did not preserve typed values")
	}

	if bytes.Contains(
		output.Bytes(),
		[]byte(sensitiveErr.Error()),
	) {
		t.Error("sensitive diagnostic detail exposed")
	}
}

func TestLoggingDiagnosticsCleanupFailure(t *testing.T) {
	report := newLoggingDiagnosticReport(
		logx.DiagnosticSnapshot{},
		true,
	)

	var output bytes.Buffer

	if report.hasObservedFailures() {
		t.Error("cleanup failure must not invent historical failures")
	}

	if err := report.emit(&output); err != nil {
		t.Fatal(err)
	}

	if output.Len() == 0 {
		t.Error("cleanup failure must emit a diagnostic report")
	}
}

func TestLoggingDiagnosticsDeliveryWithoutCleanupError(t *testing.T) {
	report := newLoggingDiagnosticReport(
		logx.DiagnosticSnapshot{
			Console: logx.ConsoleDiagnostics{
				Enabled: true,
				Delivery: logx.FailureHistory{
					Count: 1,
				},
			},
		},
		false,
	)

	var output bytes.Buffer

	if err := report.emit(&output); err != nil {
		t.Fatal(err)
	}

	if output.Len() == 0 {
		t.Error("observed failures must emit a diagnostic report")
	}

	if report.CleanupReportedFailure {
		t.Error("unexpected cleanup failure")
	}
}

type failingDiagnosticWriter struct {
	err error
}

func (w failingDiagnosticWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func TestLoggingDiagnosticsOutputFailure(t *testing.T) {
	expected := errors.New("diagnostic output failure")

	report := newLoggingDiagnosticReport(
		logx.DiagnosticSnapshot{},
		true,
	)

	err := report.emit(
		failingDiagnosticWriter{err: expected},
	)

	if !errors.Is(err, expected) {
		t.Error("diagnostic output failure not preserved")
	}
}
