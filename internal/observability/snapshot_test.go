package observability

import (
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestDiagnosticSnapshotSDKIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	local := NewLocal(nil)

	t.Cleanup(func() {
		if err := local.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})

	observer, err := NewFlowObserver(local.Telemetry())
	if err != nil {
		t.Fatal(err)
	}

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

	observer.Requested(ctx, ProtocolTCP)
	observer.Rejected(ctx, ProtocolTCP, RejectPolicy)

	observer.Requested(ctx, ProtocolTCP)

	_, tcp := observer.StartFlow(ctx, ProtocolTCP)

	tcp.Connected(
		OutcomeSuccess,
		10*time.Millisecond,
	)

	tcp.Finish(
		OutcomeSuccess,
		Transfer{
			SentBytes:     1024,
			ReceivedBytes: 2048,
		},
	)

	observer.Requested(ctx, ProtocolUDP)

	_, udp := observer.StartFlow(ctx, ProtocolUDP)

	udp.Connected(
		OutcomeSuccess,
		5*time.Millisecond,
	)

	udp.Finish(
		OutcomeCancelled,
		Transfer{
			SentBytes:         128,
			ReceivedBytes:     256,
			SentDatagrams:     2,
			ReceivedDatagrams: 3,
		},
	)

	data, err := local.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}

	collectedAt := time.Date(
		2026, 12, 10, 12, 0, 0, 0,
		time.FixedZone("test", 3600),
	)

	encoded, err := EncodeDiagnosticSnapshot(
		data,
		collectedAt,
	)
	if err != nil {
		t.Fatal(err)
	}

	if len(encoded) > maxSnapshotBytes {
		t.Fatal("snapshot exceeded size limit")
	}

	var snapshot DiagnosticSnapshot

	if err := json.Unmarshal(encoded, &snapshot); err != nil {
		t.Fatal(err)
	}

	if snapshot.SchemaVersion != 1 {
		t.Fatal("unexpected snapshot schema version")
	}

	if snapshot.Service != "hyperv-connect" {
		t.Fatal("unexpected service identity")
	}

	if !snapshot.CollectedAt.Equal(collectedAt) ||
		snapshot.CollectedAt.Location() != time.UTC {
		t.Fatal("incorrect collection timestamp")
	}

	expected := map[string]string{
		"hyperv_connect.flow.requests":              "",
		"hyperv_connect.flow.rejections":            "",
		"hyperv_connect.flow.active":                "",
		"hyperv_connect.flow.completed":             "",
		"hyperv_connect.flow.duration":              "s",
		"hyperv_connect.flow.bytes":                 "By",
		"hyperv_connect.flow.datagrams":             "",
		"hyperv_connect.transport.connect.duration": "s",
		"hyperv_connect.audit.suppressed":           "{event}",
	}

	seen := make(map[string]bool)

	var activePoints int
	var auditPoints int
	var datagramPoints int
	var histogramPoints int

	for _, point := range snapshot.Metrics {
		unit, known := expected[point.Name]
		if !known {
			t.Fatalf("unexpected metric: %s", point.Name)
		}

		if point.Unit != unit {
			t.Fatalf("incorrect metric unit: %s", point.Name)
		}

		if point.Temporality != "cumulative" {
			t.Fatal("incorrect metric temporality")
		}

		seen[point.Name] = true

		switch point.Name {
		case "hyperv_connect.flow.active":
			activePoints++

			if point.Value == nil || *point.Value != 0 {
				t.Fatal("active flows did not return to zero")
			}

			if point.Monotonic == nil || *point.Monotonic {
				t.Fatal("active flow sum must not be monotonic")
			}

		case "hyperv_connect.audit.suppressed":
			auditPoints++

			if point.Value == nil ||
				*point.Value != math.MaxInt64 {
				t.Fatal("maximum integer precision was lost")
			}

			if point.Monotonic == nil || !*point.Monotonic {
				t.Fatal("audit counter must be monotonic")
			}

		case "hyperv_connect.flow.datagrams":
			datagramPoints++

			if point.Attributes["protocol"] != "udp" {
				t.Fatal("unexpected non-UDP datagram metric")
			}

			if point.Value == nil {
				t.Fatal("missing datagram value")
			}

			switch point.Attributes["direction"] {
			case "outbound":
				if *point.Value != 2 {
					t.Fatal("incorrect outbound datagram count")
				}

			case "inbound":
				if *point.Value != 3 {
					t.Fatal("incorrect inbound datagram count")
				}

			default:
				t.Fatal("unexpected datagram direction")
			}

		case "hyperv_connect.flow.duration",
			"hyperv_connect.transport.connect.duration":
			histogramPoints++

			if point.Histogram == nil {
				t.Fatal("missing histogram aggregation")
			}

			h := point.Histogram

			if h.Count != 1 {
				t.Fatal("incorrect histogram sample count")
			}

			var count uint64

			for _, bucket := range h.BucketCounts {
				count += bucket
			}

			if count != h.Count {
				t.Fatal("inconsistent histogram buckets")
			}
		}
	}

	if len(seen) != len(expected) {
		t.Fatalf("expected all nine instruments, got %v", seen)
	}

	if activePoints != 2 ||
		auditPoints != 1 ||
		datagramPoints != 2 ||
		histogramPoints != 4 {
		t.Fatal("incorrect diagnostic metric series")
	}
}

func TestDiagnosticSnapshotEmpty(t *testing.T) {
	encoded, err := EncodeDiagnosticSnapshot(
		metricdata.ResourceMetrics{},
		time.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}

	var snapshot DiagnosticSnapshot

	if err := json.Unmarshal(encoded, &snapshot); err != nil {
		t.Fatal(err)
	}

	if snapshot.Metrics == nil ||
		len(snapshot.Metrics) != 0 {
		t.Fatal("empty snapshot must contain an empty metric array")
	}
}

// diagnosticTestSum creates synthetic SDK data without
// starting a provider or recording real network activity.
func diagnosticTestSum(
	attrs attribute.Set,
	value int64,
) metricdata.ResourceMetrics {
	return metricdata.ResourceMetrics{
		ScopeMetrics: []metricdata.ScopeMetrics{
			{
				Metrics: []metricdata.Metrics{
					{
						Name: "hyperv_connect.flow.requests",
						Data: metricdata.Sum[int64]{
							IsMonotonic: true,
							Temporality: metricdata.CumulativeTemporality,
							DataPoints: []metricdata.DataPoint[int64]{
								{
									Attributes: attrs,
									Value:      value,
								},
							},
						},
					},
				},
			},
		},
	}
}

func TestDiagnosticSnapshotIntegerPrecision(t *testing.T) {
	for _, value := range []int64{
		0,
		1,
		1<<53 + 1,
		math.MaxInt64,
	} {
		data := diagnosticTestSum(
			attribute.NewSet(
				attribute.String("protocol", "tcp"),
			),
			value,
		)

		encoded, err := EncodeDiagnosticSnapshot(
			data,
			time.Now(),
		)
		if err != nil {
			t.Fatal(err)
		}

		var snapshot DiagnosticSnapshot

		if err := json.Unmarshal(encoded, &snapshot); err != nil {
			t.Fatal(err)
		}

		if len(snapshot.Metrics) != 1 ||
			snapshot.Metrics[0].Value == nil {
			t.Fatal("missing integer counter")
		}

		if got := *snapshot.Metrics[0].Value; got != value {
			t.Fatalf("integer precision: want %d, got %d",
				value, got)
		}
	}
}
