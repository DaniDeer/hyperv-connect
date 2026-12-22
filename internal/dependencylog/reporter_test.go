package dependencylog

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"golang.org/x/time/rate"
)

type diagnosticRecord struct {
	Message    string `json:"msg"`
	Level      string `json:"level"`
	Dependency string `json:"dependency"`
	Suppressed uint64 `json:"suppressed_total"`
	Category   string `json:"diagnostic.category"`
}

func decodeDiagnosticRecords(
	t *testing.T,
	output string,
) []diagnosticRecord {
	t.Helper()

	output = strings.TrimSpace(output)

	if output == "" {
		return nil
	}

	lines := strings.Split(output, "\n")
	records := make([]diagnosticRecord, 0, len(lines))

	for _, line := range lines {
		var record diagnosticRecord

		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("decode diagnostic event: %v", err)
		}

		records = append(records, record)
	}

	return records
}

func TestReporterStructuredDiagnostic(t *testing.T) {
	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&output, nil))
	r := newReporter(logger, "test-dependency")

	r.report(slog.LevelWarn)

	records := decodeDiagnosticRecords(t, output.String())

	if len(records) != 1 {
		t.Fatalf("expected one record, got %d", len(records))
	}

	record := records[0]

	if record.Message != "dependency.diagnostic" ||
		record.Level != "WARN" ||
		record.Dependency != "test-dependency" ||
		record.Suppressed != 0 {
		t.Fatalf("unexpected record: %+v", record)
	}
}

func TestReporterRateLimit(t *testing.T) {
	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&output, nil))
	r := newReporter(logger, "test-dependency")

	// Deterministic limiter without token replenishment.
	r.limiter = rate.NewLimiter(0, 2)

	for range 5 {
		r.report(slog.LevelWarn)
	}

	records := decodeDiagnosticRecords(t, output.String())

	if len(records) != 2 {
		t.Fatalf("expected two records, got %d", len(records))
	}

	if total := r.suppressed.Load(); total != 3 {
		t.Fatalf("suppressed: got %d, want 3", total)
	}

	// Replenish the test budget without waiting for wall time.
	r.limiter = rate.NewLimiter(0, 1)

	r.report(slog.LevelError)

	records = decodeDiagnosticRecords(t, output.String())

	if len(records) != 3 {
		t.Fatalf("expected three records, got %d", len(records))
	}

	if records[2].Suppressed != 3 {
		t.Fatalf("unexpected suppression accounting: %+v", records[2])
	}
}

func TestReporterIndependentBudgets(t *testing.T) {
	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&output, nil))

	first := newReporter(logger, "first")
	second := newReporter(logger, "second")

	first.limiter = rate.NewLimiter(0, 1)
	second.limiter = rate.NewLimiter(0, 1)

	first.report(slog.LevelWarn)
	first.report(slog.LevelWarn)
	second.report(slog.LevelWarn)

	records := decodeDiagnosticRecords(t, output.String())

	if len(records) != 2 {
		t.Fatalf("expected two records, got %d", len(records))
	}

	if first.suppressed.Load() != 1 ||
		second.suppressed.Load() != 0 {
		t.Fatal("diagnostic budgets are not independent")
	}
}

func TestReporterDisabledLevel(t *testing.T) {
	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(
		&output,
		&slog.HandlerOptions{
			Level: slog.LevelWarn,
		},
	))

	r := newReporter(logger, "test-dependency")
	r.limiter = rate.NewLimiter(0, 1)

	for range 10 {
		r.report(slog.LevelDebug)
	}

	r.report(slog.LevelWarn)

	records := decodeDiagnosticRecords(t, output.String())

	if len(records) != 1 {
		t.Fatalf("expected one record, got %d", len(records))
	}

	if r.suppressed.Load() != 0 {
		t.Fatal("disabled logging consumed diagnostic budget")
	}
}

func TestReporterConcurrent(t *testing.T) {
	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&output, nil))
	r := newReporter(logger, "test-dependency")

	r.limiter = rate.NewLimiter(0, 10)

	const producers = 64

	var workers sync.WaitGroup

	for range producers {
		workers.Go(func() {
			r.report(slog.LevelWarn)
		})
	}

	workers.Wait()

	records := decodeDiagnosticRecords(t, output.String())

	if len(records) != 10 {
		t.Fatalf("expected ten records, got %d", len(records))
	}

	if total := r.suppressed.Load(); total != producers-10 {
		t.Fatalf("unexpected suppression count: %d", total)
	}
}

func TestReporterWithoutLogger(t *testing.T) {
	r := newReporter(nil, "test-dependency")

	r.report(slog.LevelError)

	if r.suppressed.Load() != 0 {
		t.Fatal("no-op logging consumed diagnostic budget")
	}
}

func TestReporterStop(t *testing.T) {
	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&output, nil))
	r := newReporter(logger, "test-dependency")

	r.report(slog.LevelWarn)

	r.stop()
	r.stop()

	before := output.String()

	r.report(slog.LevelWarn)
	r.report(slog.LevelError)

	if output.String() != before {
		t.Fatal("stopped reporter emitted diagnostics")
	}

	if r.suppressed.Load() != 0 {
		t.Fatal("stopped reporter changed suppression accounting")
	}
}

func TestReporterConcurrentStop(t *testing.T) {
	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&output, nil))
	r := newReporter(logger, "test-dependency")

	var workers sync.WaitGroup

	for range 64 {
		workers.Go(func() {
			r.report(slog.LevelWarn)
		})
	}

	for range 8 {
		workers.Go(func() {
			r.stop()
		})
	}

	workers.Wait()

	before := output.String()

	for range 10 {
		r.report(slog.LevelError)
	}

	if output.String() != before {
		t.Fatal("diagnostics emitted after concurrent stop")
	}
}
