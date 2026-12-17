package observability

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func diagnosticTestHistogram(
	points []metricdata.HistogramDataPoint[float64],
) metricdata.ResourceMetrics {
	return metricdata.ResourceMetrics{
		ScopeMetrics: []metricdata.ScopeMetrics{
			{
				Metrics: []metricdata.Metrics{
					{
						Name: "hyperv_connect.flow.duration",
						Unit: "s",
						Data: metricdata.Histogram[float64]{
							Temporality: metricdata.CumulativeTemporality,
							DataPoints:  points,
						},
					},
				},
			},
		},
	}
}

func validDiagnosticHistogramPoint() metricdata.HistogramDataPoint[float64] {
	return metricdata.HistogramDataPoint[float64]{
		Attributes: attribute.NewSet(
			attribute.String("protocol", "tcp"),
		),
		Count:        3,
		Sum:          1.5,
		Bounds:       []float64{0.1, 1},
		BucketCounts: []uint64{1, 1, 1},
	}
}

func TestDiagnosticSnapshotPointLimit(t *testing.T) {
	for _, count := range []int{
		maxSnapshotPoints,
		maxSnapshotPoints + 1,
	} {
		attrs := attribute.NewSet(
			attribute.String("protocol", "tcp"),
		)

		data := diagnosticTestSum(attrs, 1)

		instrument := &data.ScopeMetrics[0].Metrics[0]
		sum := instrument.Data.(metricdata.Sum[int64])

		sum.DataPoints = make(
			[]metricdata.DataPoint[int64],
			count,
		)

		for i := range sum.DataPoints {
			sum.DataPoints[i] = metricdata.DataPoint[int64]{
				Attributes: attrs,
				Value:      int64(i),
			}
		}

		instrument.Data = sum

		encoded, err := EncodeDiagnosticSnapshot(
			data,
			time.Now(),
		)

		if count > maxSnapshotPoints {
			if err == nil || encoded != nil {
				t.Fatal("snapshot point limit was not enforced")
			}

			if !strings.Contains(err.Error(), "point limit") {
				t.Fatalf("unexpected error: %v", err)
			}

			continue
		}

		if err != nil {
			t.Fatal(err)
		}

		var snapshot DiagnosticSnapshot

		if err := json.Unmarshal(encoded, &snapshot); err != nil {
			t.Fatal(err)
		}

		if len(snapshot.Metrics) != count {
			t.Fatal("valid snapshot boundary was not preserved")
		}
	}
}

func TestDiagnosticSnapshotHistogramBucketLimit(t *testing.T) {
	for _, count := range []int{
		maxHistogramBuckets,
		maxHistogramBuckets + 1,
	} {
		point := validDiagnosticHistogramPoint()

		point.Bounds = make([]float64, count-1)
		point.BucketCounts = make([]uint64, count)
		point.Count = testutil.CheckedUint64(t, count)
		point.Sum = float64(count)

		for i := range point.Bounds {
			point.Bounds[i] = float64(i + 1)
		}

		for i := range point.BucketCounts {
			point.BucketCounts[i] = 1
		}

		data := diagnosticTestHistogram(
			[]metricdata.HistogramDataPoint[float64]{point},
		)

		encoded, err := EncodeDiagnosticSnapshot(
			data,
			time.Now(),
		)

		if count > maxHistogramBuckets {
			if err == nil || encoded != nil {
				t.Fatal("histogram bucket limit was not enforced")
			}

			continue
		}

		if err != nil {
			t.Fatal(err)
		}

		var snapshot DiagnosticSnapshot

		if err := json.Unmarshal(encoded, &snapshot); err != nil {
			t.Fatal(err)
		}

		h := snapshot.Metrics[0].Histogram

		if h == nil || len(h.BucketCounts) != count {
			t.Fatal("valid histogram boundary was not preserved")
		}
	}
}

func TestDiagnosticSnapshotSerializedSizeLimit(t *testing.T) {
	point := validDiagnosticHistogramPoint()

	point.Bounds = make(
		[]float64,
		maxHistogramBuckets-1,
	)

	point.BucketCounts = make(
		[]uint64,
		maxHistogramBuckets,
	)

	// Large finite values increase the serialized size without
	// exceeding the permitted point or bucket count.
	for i := range point.Bounds {
		point.Bounds[i] = 1.234567890123456e100 *
			float64(i+1)
	}

	point.Count = 1 << 60
	point.Sum = 1.234567890123456e100

	point.BucketCounts[0] = point.Count

	points := make(
		[]metricdata.HistogramDataPoint[float64],
		maxSnapshotPoints,
	)

	for i := range points {
		points[i] = point
	}

	data := diagnosticTestHistogram(points)

	snapshot, err := BuildDiagnosticSnapshot(
		data,
		time.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}

	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}

	if len(raw) <= maxSnapshotBytes {
		t.Fatalf(
			"test fixture did not exceed size limit: %d bytes",
			len(raw),
		)
	}

	encoded, err := EncodeDiagnosticSnapshot(
		data,
		time.Now(),
	)

	if err == nil || encoded != nil {
		t.Fatal("serialized snapshot size limit was not enforced")
	}

	if !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDiagnosticSnapshotInvalidHistogram(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*metricdata.HistogramDataPoint[float64])
	}{
		{
			name: "negative sum",
			mutate: func(p *metricdata.HistogramDataPoint[float64]) {
				p.Sum = -1
			},
		},
		{
			name: "NaN sum",
			mutate: func(p *metricdata.HistogramDataPoint[float64]) {
				p.Sum = math.NaN()
			},
		},
		{
			name: "infinite sum",
			mutate: func(p *metricdata.HistogramDataPoint[float64]) {
				p.Sum = math.Inf(1)
			},
		},
		{
			name: "NaN bound",
			mutate: func(p *metricdata.HistogramDataPoint[float64]) {
				p.Bounds[0] = math.NaN()
			},
		},
		{
			name: "infinite bound",
			mutate: func(p *metricdata.HistogramDataPoint[float64]) {
				p.Bounds[0] = math.Inf(-1)
			},
		},
		{
			name: "duplicate bounds",
			mutate: func(p *metricdata.HistogramDataPoint[float64]) {
				p.Bounds = []float64{1, 1}
			},
		},
		{
			name: "descending bounds",
			mutate: func(p *metricdata.HistogramDataPoint[float64]) {
				p.Bounds = []float64{2, 1}
			},
		},
		{
			name: "missing bucket",
			mutate: func(p *metricdata.HistogramDataPoint[float64]) {
				p.BucketCounts = []uint64{1, 2}
			},
		},
		{
			name: "bucket sum below count",
			mutate: func(p *metricdata.HistogramDataPoint[float64]) {
				p.Count = 4
			},
		},
		{
			name: "bucket sum exceeds count",
			mutate: func(p *metricdata.HistogramDataPoint[float64]) {
				p.Count = 2
			},
		},
		{
			name: "bucket count overflow",
			mutate: func(p *metricdata.HistogramDataPoint[float64]) {
				p.Count = math.MaxUint64
				p.BucketCounts = []uint64{
					math.MaxUint64, 1, 0,
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			point := validDiagnosticHistogramPoint()

			tc.mutate(&point)

			data := diagnosticTestHistogram(
				[]metricdata.HistogramDataPoint[float64]{point},
			)

			encoded, err := EncodeDiagnosticSnapshot(
				data,
				time.Now(),
			)

			if err == nil || encoded != nil {
				t.Fatal("invalid histogram was accepted")
			}
		})
	}
}

func TestDiagnosticSnapshotInvalidMetricContract(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*metricdata.Metrics)
	}{
		{
			name: "unexpected unit",
			mutate: func(m *metricdata.Metrics) {
				m.Unit = "s"
			},
		},
		{
			name: "invalid temporality",
			mutate: func(m *metricdata.Metrics) {
				sum := m.Data.(metricdata.Sum[int64])
				sum.Temporality = metricdata.Temporality(255)
				m.Data = sum
			},
		},
		{
			name: "incorrect monotonicity",
			mutate: func(m *metricdata.Metrics) {
				sum := m.Data.(metricdata.Sum[int64])
				sum.IsMonotonic = false
				m.Data = sum
			},
		},
		{
			name: "negative monotonic counter",
			mutate: func(m *metricdata.Metrics) {
				sum := m.Data.(metricdata.Sum[int64])
				sum.DataPoints[0].Value = -1
				m.Data = sum
			},
		},
		{
			name: "unsupported gauge",
			mutate: func(m *metricdata.Metrics) {
				m.Data = metricdata.Gauge[int64]{}
			},
		},
		{
			name: "unexpected floating point sum",
			mutate: func(m *metricdata.Metrics) {
				m.Data = metricdata.Sum[float64]{}
			},
		},
		{
			name: "unexpected histogram",
			mutate: func(m *metricdata.Metrics) {
				m.Data = metricdata.Histogram[float64]{}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data := diagnosticTestSum(
				attribute.NewSet(
					attribute.String("protocol", "tcp"),
				),
				1,
			)

			tc.mutate(
				&data.ScopeMetrics[0].Metrics[0],
			)

			encoded, err := EncodeDiagnosticSnapshot(
				data,
				time.Now(),
			)

			if err == nil || encoded != nil {
				t.Fatal("invalid metric contract was accepted")
			}
		})
	}
}
