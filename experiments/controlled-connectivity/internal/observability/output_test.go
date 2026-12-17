package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

func newSnapshotOutputTestLocal(
	t *testing.T,
	level slog.Level,
) (*Local, *bytes.Buffer) {
	t.Helper()

	buffer := &bytes.Buffer{}

	logger := slog.New(
		slog.NewJSONHandler(
			buffer,
			&slog.HandlerOptions{
				Level: level,
			},
		),
	)

	local := NewLocal(logger)

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer cancel()

		if err := local.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})

	return local, buffer
}

func TestEmitSnapshotStructuredOutput(t *testing.T) {
	local, buffer := newSnapshotOutputTestLocal(
		t,
		slog.LevelInfo,
	)

	registration, err := RegisterAuditMetrics(
		local.Telemetry(),
		ProtocolTCP,
		func() uint64 {
			return math.MaxInt64
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := registration.Unregister(); err != nil {
			t.Error(err)
		}
	})

	for _, trigger := range []SnapshotTrigger{
		SnapshotPeriodic,
		SnapshotShutdown,
	} {
		t.Run(trigger.String(), func(t *testing.T) {
			buffer.Reset()

			ctx, cancel := context.WithTimeout(
				context.Background(),
				5*time.Second,
			)
			defer cancel()

			if err := local.EmitSnapshot(ctx, trigger); err != nil {
				t.Fatal(err)
			}

			type logEntry struct {
				Time      time.Time       `json:"time"`
				Level     string          `json:"level"`
				Message   string          `json:"msg"`
				Component string          `json:"component"`
				Trigger   string          `json:"trigger"`
				Snapshot  json.RawMessage `json:"snapshot"`
			}

			raw := bytes.TrimSpace(buffer.Bytes())

			if !json.Valid(raw) {
				t.Fatal("invalid structured JSON output")
			}

			if bytes.Count(buffer.Bytes(), []byte("\n")) != 1 {
				t.Fatal("expected exactly one JSON log line")
			}

			var entry logEntry

			if err := json.Unmarshal(raw, &entry); err != nil {
				t.Fatal(err)
			}

			if entry.Level != "INFO" ||
				entry.Message != "metrics.snapshot" ||
				entry.Component != "observability" ||
				entry.Trigger != trigger.String() {
				t.Fatal("incorrect snapshot log metadata")
			}

			if entry.Time.IsZero() {
				t.Fatal("missing log timestamp")
			}

			if len(entry.Snapshot) == 0 ||
				entry.Snapshot[0] != '{' {
				t.Fatal("snapshot must be a nested JSON object")
			}

			if len(entry.Snapshot) > maxSnapshotBytes {
				t.Fatal("snapshot exceeded size limit")
			}

			var snapshot DiagnosticSnapshot

			if err := json.Unmarshal(
				entry.Snapshot,
				&snapshot,
			); err != nil {
				t.Fatal(err)
			}

			if snapshot.SchemaVersion != 1 ||
				snapshot.Service != "hyperv-connect" ||
				snapshot.CollectedAt.IsZero() {
				t.Fatal("invalid snapshot identity")
			}

			if len(snapshot.Metrics) != 1 {
				t.Fatal("unexpected metric series")
			}

			point := snapshot.Metrics[0]

			if point.Name != "hyperv_connect.audit.suppressed" ||
				point.Attributes["protocol"] != "tcp" {
				t.Fatal("unexpected metric identity")
			}

			if point.Value == nil ||
				*point.Value != math.MaxInt64 {
				t.Fatal("integer precision was lost in log output")
			}

			if !bytes.Contains(
				entry.Snapshot,
				[]byte("9223372036854775807"),
			) {
				t.Fatal("exact integer representation missing")
			}
		})
	}
}

func TestEmitSnapshotInvalidTrigger(t *testing.T) {
	local, buffer := newSnapshotOutputTestLocal(
		t,
		slog.LevelInfo,
	)

	for _, trigger := range []SnapshotTrigger{0, 255} {
		if err := local.EmitSnapshot(
			context.Background(),
			trigger,
		); err == nil {
			t.Fatal("invalid trigger accepted")
		}
	}

	if buffer.Len() != 0 {
		t.Fatal("invalid trigger produced output")
	}
}

func TestEmitSnapshotCancelledContext(t *testing.T) {
	local, buffer := newSnapshotOutputTestLocal(
		t,
		slog.LevelInfo,
	)

	ctx, cancel := context.WithCancel(
		context.Background(),
	)
	cancel()

	err := local.EmitSnapshot(
		ctx,
		SnapshotPeriodic,
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected cancellation result: %v", err)
	}

	if buffer.Len() != 0 {
		t.Fatal("cancelled collection produced output")
	}
}

func TestEmitSnapshotRejectsInvalidMetricData(t *testing.T) {
	local, buffer := newSnapshotOutputTestLocal(
		t,
		slog.LevelInfo,
	)

	counter, err := local.Telemetry().Meter().Int64Counter(
		"hyperv_connect.flow.requests",
	)
	if err != nil {
		t.Fatal(err)
	}

	counter.Add(
		context.Background(),
		1,
		metric.WithAttributes(
			attribute.String(
				"protocol",
				diagnosticSensitiveMarker,
			),
		),
	)

	err = local.EmitSnapshot(
		context.Background(),
		SnapshotPeriodic,
	)

	if err == nil {
		t.Fatal("invalid metric data was accepted")
	}

	if buffer.Len() != 0 {
		t.Fatal("invalid snapshot produced partial output")
	}

	if bytes.Contains(
		[]byte(err.Error()),
		[]byte(diagnosticSensitiveMarker),
	) {
		t.Fatal("snapshot error disclosed sensitive data")
	}
}

func TestEmitSnapshotDisabledLogLevel(t *testing.T) {
	local, buffer := newSnapshotOutputTestLocal(
		t,
		slog.LevelWarn,
	)

	var collections int

	registration, err := RegisterAuditMetrics(
		local.Telemetry(),
		ProtocolTCP,
		func() uint64 {
			collections++
			return 0
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := registration.Unregister(); err != nil {
			t.Error(err)
		}
	})

	if err := local.EmitSnapshot(
		context.Background(),
		SnapshotPeriodic,
	); err != nil {
		t.Fatal(err)
	}

	if collections != 0 {
		t.Fatal("disabled output performed metric collection")
	}

	if buffer.Len() != 0 {
		t.Fatal("disabled output generated a log entry")
	}
}

func TestEmitSnapshotAfterProviderShutdown(t *testing.T) {
	buffer := &bytes.Buffer{}

	local := NewLocal(
		slog.New(
			slog.NewJSONHandler(buffer, nil),
		),
	)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	if err := local.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}

	if err := local.EmitSnapshot(
		ctx,
		SnapshotShutdown,
	); err == nil {
		t.Fatal("collection succeeded after provider shutdown")
	}

	if buffer.Len() != 0 {
		t.Fatal("closed provider produced diagnostic output")
	}
}
