package hostevidence

import (
	"errors"
	"strings"
	"testing"
)

func TestFinalMetricSnapshotInvalidQuery(t *testing.T) {
	t.Parallel()

	snapshot := finalMetricTestSnapshot(t,
		hostEvidenceTestMetric(
			"flow.active", "tcp", 0, "", "", false,
		),
	)

	tests := []struct {
		name           string
		metric         string
		protocol       string
		dimension      string
		dimensionValue string
	}{
		{
			name:     "missing metric",
			protocol: "tcp",
		},
		{
			name:   "missing protocol",
			metric: "flow.active",
		},
		{
			name:      "missing dimension value",
			metric:    "flow.active",
			protocol:  "tcp",
			dimension: "outcome",
		},
		{
			name:           "missing dimension",
			metric:         "flow.active",
			protocol:       "tcp",
			dimensionValue: "success",
		},
		{
			name:           "reserved protocol dimension",
			metric:         "flow.active",
			protocol:       "tcp",
			dimension:      "protocol",
			dimensionValue: "tcp",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value, found, err := snapshot.findSum(
				tt.metric,
				tt.protocol,
				tt.dimension,
				tt.dimensionValue,
				false,
			)

			if value != 0 || found ||
				!errors.Is(err, errInvalidFinalMetricSum) {
				t.Fatalf(
					"findSum() = (%d, %t, %v), want invalid query",
					value, found, err,
				)
			}
		})
	}
}

func TestFinalMetricSnapshotInvalidOptionalSum(t *testing.T) {
	t.Parallel()

	valid := hostEvidenceTestMetric(
		"flow.active", "udp", 1, "", "", false,
	)

	tests := map[string][]string{
		"duplicate points": {valid, valid},
		"invalid value": {
			strings.Replace(valid, `"value":1`, `"value":-1`, 1),
		},
		"invalid attributes": {
			strings.Replace(valid, `"attributes":`, `"unrecognized":`, 1),
		},
		"missing protocol": {
			strings.Replace(valid, `"protocol":`, `"unrecognized":`, 1),
		},
		"empty protocol": {
			strings.Replace(valid, `"protocol":"udp"`, `"protocol":""`, 1),
		},
		"additional attribute": {
			strings.Replace(
				valid,
				`"protocol":"udp"`,
				`"protocol":"udp","unexpected":true`,
				1,
			),
		},
	}

	for name, points := range tests {
		t.Run(name, func(t *testing.T) {
			if len(points) == 1 && points[0] == valid {
				t.Fatal("test mutation did not change metric point")
			}

			snapshot := finalMetricTestSnapshot(t, points...)

			value, found, err := snapshot.findSum(
				"flow.active", "udp", "", "", false,
			)

			if value != 0 || found ||
				!errors.Is(err, errInvalidFinalMetricSum) {
				t.Fatalf(
					"findSum() = (%d, %t, %v), want invalid metric",
					value, found, err,
				)
			}
		})
	}
}

func TestFinalMetricSnapshotUnrelatedPoints(t *testing.T) {
	t.Parallel()

	snapshot := finalMetricTestSnapshot(t,
		hostEvidenceTestMetric(
			"flow.active", "udp", 5, "", "", false,
		),
		hostEvidenceTestMetric(
			"flow.active", "tcp", 3, "", "", false,
		),
		hostEvidenceTestMetric(
			"flow.completed", "udp", 9,
			"outcome", "success", true,
		),
		`{"name":"unrelated.metric","type":"gauge","value":42}`,
	)

	value, err := snapshot.sum(
		"flow.active", "udp", "", "", false,
	)

	if err != nil || value != 5 {
		t.Fatalf("sum() = (%d, %v), want (5, nil)", value, err)
	}
}
