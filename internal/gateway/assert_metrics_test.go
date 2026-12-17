package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/DaniDeer/hyperv-connect/internal/observability"
)

// assertNoExternalForwardingActivity verifies that internal
// service traffic produces no external forwarding activity.
func assertNoExternalForwardingActivity(
	t *testing.T,
	ctx context.Context,
	r *Runtime,
) {
	t.Helper()

	data, err := r.telemetry.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}

	snapshot, err := observability.BuildDiagnosticSnapshot(
		data,
		time.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}

	for _, point := range snapshot.Metrics {
		if point.Name == "hyperv_connect.audit.suppressed" {
			if point.Value == nil || *point.Value != 0 {
				t.Fatal("unexpected suppressed audit events")
			}

			continue
		}

		if point.Histogram != nil {
			if point.Histogram.Count != 0 {
				t.Fatalf(
					"unexpected external forwarding histogram: %s",
					point.Name,
				)
			}

			continue
		}

		if point.Value == nil || *point.Value != 0 {
			t.Fatalf(
				"unexpected external forwarding metric: %s",
				point.Name,
			)
		}
	}
}

func collectRuntimeAuditSuppression(
	t *testing.T,
	r *Runtime,
) map[string]int64 {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	snapshot, err := r.telemetry.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}

	values := make(map[string]int64)

	for _, scope := range snapshot.ScopeMetrics {
		for _, instrument := range scope.Metrics {
			if instrument.Name !=
				"hyperv_connect.audit.suppressed" {
				continue
			}

			sum, ok := instrument.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatal("unexpected audit metric aggregation")
			}

			if !sum.IsMonotonic {
				t.Fatal("audit counter must be monotonic")
			}

			if sum.Temporality != metricdata.CumulativeTemporality {
				t.Fatal("audit counter must be cumulative")
			}

			for _, point := range sum.DataPoints {
				protocol, ok := point.Attributes.Value(
					attribute.Key("protocol"),
				)

				if !ok {
					t.Fatal("missing audit protocol attribute")
				}

				key := protocol.AsString()

				if key != "tcp" && key != "udp" {
					t.Fatalf("unexpected protocol: %s", key)
				}

				if _, exists := values[key]; exists {
					t.Fatalf("duplicate metric series: %s", key)
				}

				values[key] = point.Value
			}
		}
	}

	if len(values) != 2 {
		t.Fatalf("expected two protocol series, got %v", values)
	}

	return values
}

func parseFinalRuntimeSnapshot(
	t *testing.T,
	raw []byte,
) observability.DiagnosticSnapshot {
	t.Helper()

	if !json.Valid(raw) {
		t.Fatal("expected exactly one valid JSON snapshot")
	}

	if bytes.Contains(raw, []byte("\n")) {
		t.Fatal("multiple final snapshot records")
	}

	var entry struct {
		Message   string                           `json:"msg"`
		Level     string                           `json:"level"`
		Component string                           `json:"component"`
		Trigger   string                           `json:"trigger"`
		Snapshot  observability.DiagnosticSnapshot `json:"snapshot"`
	}

	if err := json.Unmarshal(raw, &entry); err != nil {
		t.Fatal(err)
	}

	if entry.Message != "metrics.snapshot" ||
		entry.Level != "INFO" ||
		entry.Component != "observability" ||
		entry.Trigger != "shutdown" {
		t.Fatal("incorrect final snapshot metadata")
	}

	if entry.Snapshot.Service != "hyperv-connect" ||
		entry.Snapshot.SchemaVersion != 1 {
		t.Fatal("incorrect final snapshot identity")
	}

	return entry.Snapshot
}

func assertFinalRuntimeSnapshot(
	t *testing.T,
	raw []byte,
) {
	t.Helper()

	snapshot := parseFinalRuntimeSnapshot(t, raw)

	expected := map[string]int64{
		"hyperv_connect.flow.requests":        1,
		"hyperv_connect.flow.active":          0,
		"hyperv_connect.flow.completed":       1,
		"hyperv_connect.flow.bytes/outbound":  1024,
		"hyperv_connect.flow.bytes/inbound":   2048,
		"hyperv_connect.audit.suppressed/tcp": 0,
		"hyperv_connect.audit.suppressed/udp": 0,
	}

	seen := make(map[string]bool)

	for _, point := range snapshot.Metrics {
		key := point.Name

		switch point.Name {
		case "hyperv_connect.flow.bytes":
			key += "/" + point.Attributes["direction"]

		case "hyperv_connect.audit.suppressed":
			key += "/" + point.Attributes["protocol"]
		}

		want, known := expected[key]
		if !known {
			continue
		}

		if seen[key] {
			t.Fatalf("duplicate metric series: %s", key)
		}

		if point.Value == nil || *point.Value != want {
			t.Fatalf("incorrect final metric: %s", key)
		}

		if point.Name == "hyperv_connect.flow.completed" &&
			point.Attributes["outcome"] != "success" {
			t.Fatal("incorrect completed flow outcome")
		}

		seen[key] = true
	}

	if len(seen) != len(expected) {
		t.Fatalf(
			"missing final metric accounting: got %d, want %d",
			len(seen),
			len(expected),
		)
	}
}

func capacityMetric(
	t *testing.T,
	ctx context.Context,
	r *Runtime,
	name string,
	protocol string,
	attribute string,
	value string,
) int64 {
	t.Helper()

	data, err := r.telemetry.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}

	snapshot, err := observability.BuildDiagnosticSnapshot(
		data,
		time.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}

	return snapshotMetric(
		t,
		snapshot,
		name,
		protocol,
		attribute,
		value,
	)
}

// snapshotMetric evaluates a metric independently of
// the runtime and the telemetry provider lifecycle.
func snapshotMetric(
	t *testing.T,
	snapshot observability.DiagnosticSnapshot,
	name string,
	protocol string,
	attribute string,
	value string,
) int64 {
	t.Helper()

	var total int64

	for _, point := range snapshot.Metrics {
		if point.Name != name ||
			point.Attributes["protocol"] != protocol {
			continue
		}

		if attribute != "" &&
			point.Attributes[attribute] != value {
			continue
		}

		if point.Value == nil {
			t.Fatalf("unexpected metric type: %s", name)
		}

		total += *point.Value
	}

	return total
}

// extractShutdownSnapshot selects the single final metric
// snapshot from a mixed structured logging stream.
func extractShutdownSnapshot(
	t *testing.T,
	raw []byte,
) observability.DiagnosticSnapshot {
	t.Helper()

	var snapshots [][]byte

	for _, line := range bytes.Split(
		bytes.TrimSpace(raw),
		[]byte("\n"),
	) {
		if len(line) == 0 {
			continue
		}

		var entry struct {
			Message string `json:"msg"`
		}

		if err := json.Unmarshal(line, &entry); err != nil {
			t.Fatal(err)
		}

		if entry.Message == "metrics.snapshot" {
			snapshots = append(snapshots, line)
		}
	}

	if len(snapshots) != 1 {
		t.Fatalf(
			"expected one final diagnostic snapshot, got %d",
			len(snapshots),
		)
	}

	return parseFinalRuntimeSnapshot(t, snapshots[0])
}
