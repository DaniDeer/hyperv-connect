package observability

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

const (
	snapshotSchemaVersion = 1
	maxSnapshotPoints     = 128
	maxSnapshotBytes      = 64 * 1024
	maxHistogramBuckets   = 64
)

// DiagnosticSnapshot contains bounded local diagnostic data.
// It is not an OTLP export representation.
type DiagnosticSnapshot struct {
	SchemaVersion int               `json:"schemaVersion"`
	Service       string            `json:"service"`
	CollectedAt   time.Time         `json:"collectedAt"`
	Metrics       []DiagnosticPoint `json:"metrics"`
}

// DiagnosticPoint preserves the aggregation of a single
// metric attribute set.
type DiagnosticPoint struct {
	Name        string            `json:"name"`
	Unit        string            `json:"unit"`
	Type        string            `json:"type"`
	Attributes  map[string]string `json:"attributes"`
	Temporality string            `json:"temporality"`

	Value     *int64               `json:"value,omitempty"`
	Monotonic *bool                `json:"monotonic,omitempty"`
	Histogram *DiagnosticHistogram `json:"histogram,omitempty"`
}

// DiagnosticHistogram preserves explicit histogram buckets.
type DiagnosticHistogram struct {
	Count        uint64    `json:"count"`
	Sum          float64   `json:"sum"`
	Bounds       []float64 `json:"bounds"`
	BucketCounts []uint64  `json:"bucketCounts"`
}

type diagnosticMetricContract struct {
	unit      string
	kind      string
	attribute string
	monotonic bool
}

func metricContract(
	name string,
) (diagnosticMetricContract, bool) {
	switch name {
	case "hyperv_connect.flow.requests":
		return diagnosticMetricContract{
			kind: "sum", monotonic: true,
		}, true

	case "hyperv_connect.flow.rejections":
		return diagnosticMetricContract{
			kind: "sum", attribute: "reason",
			monotonic: true,
		}, true

	case "hyperv_connect.flow.active":
		return diagnosticMetricContract{
			kind: "sum",
		}, true

	case "hyperv_connect.flow.completed":
		return diagnosticMetricContract{
			kind: "sum", attribute: "outcome",
			monotonic: true,
		}, true

	case "hyperv_connect.flow.duration":
		return diagnosticMetricContract{
			kind: "histogram", unit: "s",
		}, true

	case "hyperv_connect.flow.bytes":
		return diagnosticMetricContract{
			kind: "sum", unit: "By",
			attribute: "direction",
			monotonic: true,
		}, true

	case "hyperv_connect.flow.datagrams":
		return diagnosticMetricContract{
			kind: "sum", attribute: "direction",
			monotonic: true,
		}, true

	case "hyperv_connect.transport.connect.duration":
		return diagnosticMetricContract{
			kind: "histogram", unit: "s",
			attribute: "outcome",
		}, true

	case "hyperv_connect.audit.suppressed":
		return diagnosticMetricContract{
			kind: "sum", unit: "{event}",
			monotonic: true,
		}, true

	default:
		return diagnosticMetricContract{}, false
	}
}

func validDiagnosticAttribute(key, value string) bool {
	switch key {
	case "protocol":
		switch value {
		case "tcp", "udp", "unknown":
			return true
		}

	case "reason":
		switch value {
		case "policy", "capacity", "shutdown",
			"mode", "invalid_destination",
			"endpoint", "unknown":
			return true
		}

	case "outcome":
		switch value {
		case "success", "cancelled", "idle_timeout",
			"connect_error", "relay_error", "unknown":
			return true
		}

	case "direction":
		return value == "inbound" || value == "outbound"
	}

	return false
}

// diagnosticAttributes rejects unrecognized keys and values.
// Errors deliberately exclude original attribute contents.
func diagnosticAttributes(
	set attribute.Set,
	contract diagnosticMetricContract,
) (map[string]string, error) {
	expected := 1

	if contract.attribute != "" {
		expected++
	}

	if set.Len() != expected {
		return nil, fmt.Errorf(
			"unexpected metric attribute count",
		)
	}

	result := make(map[string]string, expected)

	iter := set.Iter()

	for iter.Next() {
		kv := iter.Attribute()
		key := string(kv.Key)

		if key != "protocol" && key != contract.attribute {
			return nil, fmt.Errorf(
				"unexpected metric attribute",
			)
		}

		if kv.Value.Type() != attribute.STRING {
			return nil, fmt.Errorf(
				"invalid metric attribute type",
			)
		}

		value := kv.Value.AsString()

		if !validDiagnosticAttribute(key, value) {
			return nil, fmt.Errorf(
				"invalid metric attribute value",
			)
		}

		result[key] = value
	}

	if _, ok := result["protocol"]; !ok {
		return nil, fmt.Errorf("missing metric protocol")
	}

	if contract.attribute != "" {
		if _, ok := result[contract.attribute]; !ok {
			return nil, fmt.Errorf(
				"missing required metric attribute",
			)
		}
	}

	return result, nil
}

func diagnosticTemporality(
	value metricdata.Temporality,
) (string, error) {
	switch value {
	case metricdata.CumulativeTemporality:
		return "cumulative", nil

	case metricdata.DeltaTemporality:
		return "delta", nil

	default:
		return "", fmt.Errorf(
			"unsupported metric temporality",
		)
	}
}

// BuildDiagnosticSnapshot converts known hyperv-connect
// instruments into a bounded local diagnostic representation.
//
// Unknown instruments are omitted. Invalid data belonging to
// known instruments causes the snapshot to be rejected.
func BuildDiagnosticSnapshot(
	data metricdata.ResourceMetrics,
	collectedAt time.Time,
) (DiagnosticSnapshot, error) {
	result := DiagnosticSnapshot{
		SchemaVersion: snapshotSchemaVersion,
		Service:       "hyperv-connect",
		CollectedAt:   collectedAt.UTC(),
		Metrics:       make([]DiagnosticPoint, 0),
	}

	appendPoint := func(point DiagnosticPoint) error {
		if len(result.Metrics) >= maxSnapshotPoints {
			return fmt.Errorf(
				"diagnostic snapshot point limit exceeded",
			)
		}

		result.Metrics = append(result.Metrics, point)

		return nil
	}

	for _, scope := range data.ScopeMetrics {
		for _, instrument := range scope.Metrics {
			contract, known := metricContract(
				instrument.Name,
			)

			if !known {
				continue
			}

			if instrument.Unit != contract.unit {
				return DiagnosticSnapshot{},
					fmt.Errorf("unexpected metric unit")
			}

			switch aggregation := instrument.Data.(type) {
			case metricdata.Sum[int64]:
				if contract.kind != "sum" ||
					aggregation.IsMonotonic != contract.monotonic {
					return DiagnosticSnapshot{},
						fmt.Errorf("unexpected sum aggregation")
				}

				temporality, err := diagnosticTemporality(
					aggregation.Temporality,
				)
				if err != nil {
					return DiagnosticSnapshot{}, err
				}

				for _, point := range aggregation.DataPoints {
					attrs, err := diagnosticAttributes(
						point.Attributes,
						contract,
					)
					if err != nil {
						return DiagnosticSnapshot{}, err
					}

					value := point.Value
					monotonic := aggregation.IsMonotonic

					if monotonic && value < 0 {
						return DiagnosticSnapshot{},
							fmt.Errorf("negative monotonic counter")
					}

					err = appendPoint(DiagnosticPoint{
						Name:        instrument.Name,
						Unit:        contract.unit,
						Type:        "sum",
						Attributes:  attrs,
						Temporality: temporality,
						Value:       &value,
						Monotonic:   &monotonic,
					})
					if err != nil {
						return DiagnosticSnapshot{}, err
					}
				}

			case metricdata.Histogram[float64]:
				if contract.kind != "histogram" {
					return DiagnosticSnapshot{},
						fmt.Errorf("unexpected histogram aggregation")
				}

				temporality, err := diagnosticTemporality(
					aggregation.Temporality,
				)
				if err != nil {
					return DiagnosticSnapshot{}, err
				}

				for _, point := range aggregation.DataPoints {
					attrs, err := diagnosticAttributes(
						point.Attributes,
						contract,
					)
					if err != nil {
						return DiagnosticSnapshot{}, err
					}

					if len(point.BucketCounts) > maxHistogramBuckets ||
						len(point.BucketCounts) != len(point.Bounds)+1 {
						return DiagnosticSnapshot{},
							fmt.Errorf("invalid histogram bucket count")
					}

					if math.IsNaN(point.Sum) ||
						math.IsInf(point.Sum, 0) ||
						point.Sum < 0 {
						return DiagnosticSnapshot{},
							fmt.Errorf("invalid histogram sum")
					}

					for i, bound := range point.Bounds {
						if math.IsNaN(bound) ||
							math.IsInf(bound, 0) ||
							(i > 0 && bound <= point.Bounds[i-1]) {
							return DiagnosticSnapshot{},
								fmt.Errorf("invalid histogram bounds")
						}
					}

					var total uint64

					for _, count := range point.BucketCounts {
						if count > point.Count-total {
							return DiagnosticSnapshot{},
								fmt.Errorf("invalid histogram count")
						}

						total += count
					}

					if total != point.Count {
						return DiagnosticSnapshot{},
							fmt.Errorf("inconsistent histogram count")
					}

					histogram := &DiagnosticHistogram{
						Count: point.Count,
						Sum:   point.Sum,
						Bounds: append(
							[]float64{},
							point.Bounds...,
						),
						BucketCounts: append(
							[]uint64{},
							point.BucketCounts...,
						),
					}

					err = appendPoint(DiagnosticPoint{
						Name:        instrument.Name,
						Unit:        contract.unit,
						Type:        "histogram",
						Attributes:  attrs,
						Temporality: temporality,
						Histogram:   histogram,
					})
					if err != nil {
						return DiagnosticSnapshot{}, err
					}
				}

			default:
				return DiagnosticSnapshot{},
					fmt.Errorf("unsupported metric aggregation")
			}
		}
	}

	return result, nil
}

// EncodeDiagnosticSnapshot builds and serializes a snapshot
// without emitting partial output on validation failure.
func EncodeDiagnosticSnapshot(
	data metricdata.ResourceMetrics,
	collectedAt time.Time,
) ([]byte, error) {
	snapshot, err := BuildDiagnosticSnapshot(
		data,
		collectedAt,
	)
	if err != nil {
		return nil, err
	}

	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf(
			"encode diagnostic snapshot: %w",
			err,
		)
	}

	if len(encoded) > maxSnapshotBytes {
		return nil, fmt.Errorf(
			"diagnostic snapshot size limit exceeded",
		)
	}

	return encoded, nil
}
