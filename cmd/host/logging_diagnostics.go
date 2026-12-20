package main

import (
	"encoding/json"
	"io"

	"github.com/DaniDeer/go-logx/logx"
	"github.com/DaniDeer/hyperv-connect/internal/observability"
)

// loggingDiagnosticReport contains sanitized historical
// logging failure evidence.
//
// The counters describe independent observation domains.
// They are neither current health indicators nor exact
// counts of lost log records.
type loggingDiagnosticReport struct {
	Level                  string `json:"level"`
	Message                string `json:"msg"`
	ServiceName            string `json:"service.name"`
	CleanupReportedFailure bool   `json:"cleanup.reported_failure"`
	ConsoleEnabled         bool   `json:"console.enabled"`
	ConsoleDelivery        uint64 `json:"console.delivery.failures"`
	FileEnabled            bool   `json:"file.enabled"`
	FileDelivery           uint64 `json:"file.delivery.failures"`
	FileBufferedDelivery   uint64 `json:"file.buffered_delivery.failures"`
	FileMaintenance        uint64 `json:"file.maintenance.failures"`
}

func newLoggingDiagnosticReport(
	snapshot logx.DiagnosticSnapshot,
	cleanupFailed bool,
) loggingDiagnosticReport {
	return loggingDiagnosticReport{
		Level:                  "ERROR",
		Message:                "logging.diagnostics",
		ServiceName:            observability.ServiceName,
		CleanupReportedFailure: cleanupFailed,
		ConsoleEnabled:         snapshot.Console.Enabled,
		ConsoleDelivery:        snapshot.Console.Delivery.Count,
		FileEnabled:            snapshot.File.Enabled,
		FileDelivery:           snapshot.File.Delivery.Count,
		FileBufferedDelivery:   snapshot.File.BufferedDelivery.Count,
		FileMaintenance:        snapshot.File.Maintenance.Count,
	}
}

func (r loggingDiagnosticReport) hasObservedFailures() bool {
	return r.ConsoleDelivery != 0 ||
		r.FileDelivery != 0 ||
		r.FileBufferedDelivery != 0 ||
		r.FileMaintenance != 0
}

// emit writes failure evidence independently of the managed
// logger. A successful logging lifecycle produces no report.
func (r loggingDiagnosticReport) emit(output io.Writer) error {
	if !r.CleanupReportedFailure && !r.hasObservedFailures() {
		return nil
	}

	return json.NewEncoder(output).Encode(r)
}
