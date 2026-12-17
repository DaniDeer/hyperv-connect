package observability

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/resource"
)

const diagnosticSensitiveMarker = "SENSITIVE_TEST_MARKER"

func TestDiagnosticSnapshotRejectsUnsafeAttributes(t *testing.T) {
	tests := []struct {
		name  string
		attrs attribute.Set
	}{
		{
			name: "unexpected attribute key",
			attrs: attribute.NewSet(
				attribute.String("destination", diagnosticSensitiveMarker),
			),
		},
		{
			name: "unexpected additional attribute",
			attrs: attribute.NewSet(
				attribute.String("protocol", "tcp"),
				attribute.String("destination", diagnosticSensitiveMarker),
			),
		},
		{
			name: "arbitrary protocol value",
			attrs: attribute.NewSet(
				attribute.String("protocol", diagnosticSensitiveMarker),
			),
		},
		{
			name: "individual destination address",
			attrs: attribute.NewSet(
				attribute.String("protocol", "192.0.2.10"),
			),
		},
		{
			name:  "missing protocol",
			attrs: attribute.NewSet(),
		},
		{
			name: "invalid integer attribute",
			attrs: attribute.NewSet(
				attribute.Int("protocol", 123),
			),
		},
		{
			name: "invalid slice attribute",
			attrs: attribute.NewSet(
				attribute.StringSlice(
					"protocol",
					[]string{diagnosticSensitiveMarker},
				),
			),
		},
		{
			name: "SDK overflow attribute",
			attrs: attribute.NewSet(
				attribute.Bool("otel.metric.overflow", true),
			),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data := diagnosticTestSum(tc.attrs, 1)

			encoded, err := EncodeDiagnosticSnapshot(
				data,
				time.Now(),
			)

			if err == nil {
				t.Fatal("unsafe metric attributes were accepted")
			}

			if encoded != nil {
				t.Fatal("validation failure returned partial output")
			}

			if strings.Contains(
				err.Error(),
				diagnosticSensitiveMarker,
			) {
				t.Fatal("validation error disclosed sensitive input")
			}

			if strings.Contains(err.Error(), "192.0.2.10") {
				t.Fatal("validation error disclosed destination")
			}
		})
	}
}

func TestDiagnosticSnapshotOmitsUnapprovedData(t *testing.T) {
	data := diagnosticTestSum(
		attribute.NewSet(
			attribute.String("protocol", "tcp"),
		),
		42,
	)

	data.Resource = resource.NewSchemaless(
		attribute.String(
			"service.name",
			diagnosticSensitiveMarker,
		),
		attribute.String(
			"host.name",
			diagnosticSensitiveMarker,
		),
	)

	metrics := &data.ScopeMetrics[0].Metrics

	aggregation := (*metrics)[0].Data.(metricdata.Sum[int64])

	aggregation.DataPoints[0].Exemplars =
		[]metricdata.Exemplar[int64]{
			{
				Value: 42,
				Time:  time.Now(),
				FilteredAttributes: []attribute.KeyValue{
					attribute.String(
						"destination",
						diagnosticSensitiveMarker,
					),
				},
				TraceID: bytes.Repeat([]byte{0xab}, 16),
				SpanID:  bytes.Repeat([]byte{0xcd}, 8),
			},
		}

	(*metrics)[0].Data = aggregation

	// An unrelated instrument must not become part of the
	// hyperv-connect diagnostic output automatically.
	*metrics = append(
		*metrics,
		metricdata.Metrics{
			Name:        diagnosticSensitiveMarker,
			Description: diagnosticSensitiveMarker,
			Unit:        diagnosticSensitiveMarker,
			Data: metricdata.Sum[int64]{
				IsMonotonic: true,
				Temporality: metricdata.CumulativeTemporality,
				DataPoints: []metricdata.DataPoint[int64]{
					{
						Attributes: attribute.NewSet(
							attribute.String(
								"credential",
								diagnosticSensitiveMarker,
							),
						),
						Value: 999,
					},
				},
			},
		},
	)

	encoded, err := EncodeDiagnosticSnapshot(
		data,
		time.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}

	for _, forbidden := range []string{
		diagnosticSensitiveMarker,
		"host.name",
		"destination",
		"credential",
		"exemplars",
		"traceId",
		"spanId",
		"TraceID",
		"SpanID",
	} {
		if bytes.Contains(encoded, []byte(forbidden)) {
			t.Fatalf("unexpected diagnostic field: %s", forbidden)
		}
	}

	var snapshot DiagnosticSnapshot

	if err := json.Unmarshal(encoded, &snapshot); err != nil {
		t.Fatal(err)
	}

	if snapshot.Service != "hyperv-connect" {
		t.Fatal("resource attributes changed service identity")
	}

	if len(snapshot.Metrics) != 1 {
		t.Fatal("unapproved instrument was not omitted")
	}

	point := snapshot.Metrics[0]

	if point.Name != "hyperv_connect.flow.requests" ||
		point.Value == nil ||
		*point.Value != 42 {
		t.Fatal("approved metric was not preserved")
	}
}

func TestDiagnosticSnapshotRejectsPartialOutput(t *testing.T) {
	data := diagnosticTestSum(
		attribute.NewSet(
			attribute.String("protocol", "tcp"),
		),
		42,
	)

	instrument := &data.ScopeMetrics[0].Metrics[0]

	aggregation := instrument.Data.(metricdata.Sum[int64])

	// Place a valid data point before an invalid one.
	aggregation.DataPoints = append(
		aggregation.DataPoints,
		metricdata.DataPoint[int64]{
			Attributes: attribute.NewSet(
				attribute.String(
					"protocol",
					diagnosticSensitiveMarker,
				),
			),
			Value: 123,
		},
	)

	instrument.Data = aggregation

	snapshot, err := BuildDiagnosticSnapshot(
		data,
		time.Now(),
	)

	if err == nil {
		t.Fatal("invalid snapshot was accepted")
	}

	if len(snapshot.Metrics) != 0 ||
		snapshot.SchemaVersion != 0 {
		t.Fatal("partial snapshot returned on failure")
	}

	encoded, err := EncodeDiagnosticSnapshot(
		data,
		time.Now(),
	)

	if err == nil || encoded != nil {
		t.Fatal("partial JSON returned on failure")
	}
}
