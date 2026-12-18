package dependencylog

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/go-logr/logr"
	"golang.org/x/time/rate"
)

func TestOTelVerbosityMapping(t *testing.T) {
	tests := []struct {
		level int
		want  slog.Level
	}{
		{0, slog.LevelWarn},
		{1, slog.LevelWarn},
		{2, slog.LevelInfo},
		{4, slog.LevelInfo},
		{5, slog.LevelDebug},
		{8, slog.LevelDebug},
		{100, slog.LevelDebug},
	}

	for _, tt := range tests {
		if got := otelVerbosityLevel(tt.level); got != tt.want {
			t.Errorf(
				"verbosity %d: got %s, want %s",
				tt.level, got, tt.want,
			)
		}
	}
}

func TestOTelLogSinkPrivacy(t *testing.T) {
	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(
		&output,
		&slog.HandlerOptions{
			Level: slog.LevelDebug,
		},
	))

	r := newReporter(logger, "opentelemetry")

	upstream := logr.New(&otelLogSink{
		reporter: r,
	}).WithName(
		"sensitive-logger-name",
	).WithValues(
		"sensitive-attribute-key",
		"sensitive-attribute-value",
	)

	upstream.V(1).Info("sensitive-warning")
	upstream.V(4).Info("sensitive-information")
	upstream.V(8).Info("sensitive-debug")

	upstream.Error(
		errors.New("sensitive-error"),
		"sensitive-error-message",
		"endpoint",
		"sensitive-endpoint",
	)

	data := output.String()

	if strings.Contains(data, "sensitive-") {
		t.Fatal("external OpenTelemetry content leaked")
	}

	records := decodeDiagnosticRecords(t, data)

	expected := []string{
		"WARN",
		"INFO",
		"DEBUG",
		"ERROR",
	}

	if len(records) != len(expected) {
		t.Fatalf("unexpected diagnostic count: %d", len(records))
	}

	for i, record := range records {
		if record.Message != "dependency.diagnostic" ||
			record.Dependency != "opentelemetry" ||
			record.Level != expected[i] {
			t.Fatalf("unexpected diagnostic: %+v", record)
		}
	}

	r.stop()

	upstream.Error(
		errors.New("post-shutdown-error"),
		"post-shutdown-message",
	)

	if output.String() != data {
		t.Fatal("OpenTelemetry logging continued after stop")
	}

	if upstream.V(1).Enabled() {
		t.Fatal("stopped OpenTelemetry reporter remains enabled")
	}
}

func TestOTelLogSinkLevelFiltering(t *testing.T) {
	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(
		&output,
		&slog.HandlerOptions{
			Level: slog.LevelWarn,
		},
	))

	r := newReporter(logger, "opentelemetry")
	r.limiter = rate.NewLimiter(0, 1)

	upstream := logr.New(&otelLogSink{
		reporter: r,
	})

	for range 10 {
		upstream.V(4).Info("disabled-info")
		upstream.V(8).Info("disabled-debug")
	}

	upstream.V(1).Info("enabled-warning")

	records := decodeDiagnosticRecords(t, output.String())

	if len(records) != 1 || records[0].Level != "WARN" {
		t.Fatalf("unexpected level filtering: %+v", records)
	}

	if r.suppressed.Load() != 0 {
		t.Fatal("disabled levels consumed diagnostic budget")
	}
}

func TestOTelErrorHandler(t *testing.T) {
	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&output, nil))
	r := newReporter(logger, "opentelemetry")

	handler := &otelErrorHandler{
		reporter: r,
	}

	handler.Handle(nil)
	handler.Handle(errors.New("sensitive-provider-error"))

	data := output.String()

	if strings.Contains(data, "sensitive-") {
		t.Fatal("OpenTelemetry error content leaked")
	}

	records := decodeDiagnosticRecords(t, data)

	if len(records) != 1 ||
		records[0].Level != "ERROR" ||
		records[0].Dependency != "opentelemetry" {
		t.Fatalf("unexpected error diagnostic: %+v", records)
	}

	r.stop()

	handler.Handle(errors.New("post-shutdown-error"))

	if output.String() != data {
		t.Fatal("OpenTelemetry error handler continued after stop")
	}
}

func TestOTelIndependentDiagnosticBudgets(t *testing.T) {
	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&output, nil))

	logReporter := newReporter(logger, "opentelemetry")
	errorReporter := newReporter(logger, "opentelemetry")

	logReporter.limiter = rate.NewLimiter(0, 1)
	errorReporter.limiter = rate.NewLimiter(0, 1)

	upstream := logr.New(&otelLogSink{
		reporter: logReporter,
	})

	handler := &otelErrorHandler{
		reporter: errorReporter,
	}

	upstream.V(1).Info("first")
	upstream.V(1).Info("suppressed")

	handler.Handle(errors.New("provider-error"))

	records := decodeDiagnosticRecords(t, output.String())

	if len(records) != 2 {
		t.Fatalf("unexpected diagnostic count: %d", len(records))
	}

	if records[0].Level != "WARN" ||
		records[1].Level != "ERROR" {
		t.Fatalf("unexpected diagnostic records: %+v", records)
	}

	if logReporter.suppressed.Load() != 1 ||
		errorReporter.suppressed.Load() != 0 {
		t.Fatal("OpenTelemetry diagnostic budgets are not independent")
	}
}
