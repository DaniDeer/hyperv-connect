package hostevidence

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func TestReadFinalMetricSnapshotValid(t *testing.T) {
	t.Parallel()

	point := hostEvidenceTestMetric(
		"flow.active", "tcp", 0, "", "", false,
	)

	tests := []struct {
		name   string
		points []string
	}{
		{name: "empty metric collection"},
		{name: "single point", points: []string{point}},
		{
			name:   "maximum point count",
			points: make([]string, maxFinalMetricPoints),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for i := range tt.points {
				tt.points[i] = point
			}

			record := decodeHostEvidenceTestRecord(
				t,
				`{"snapshot":{"schemaVersion":1,`+
					`"service":"hyperv-connect","metrics":[`+
					strings.Join(tt.points, ",")+`]}}`,
			)

			snapshot, err := readFinalMetricSnapshot(record)
			if err != nil {
				t.Fatalf("readFinalMetricSnapshot() failed: %v", err)
			}

			if len(snapshot.metrics) != len(tt.points) {
				t.Fatalf(
					"metric count = %d, want %d",
					len(snapshot.metrics),
					len(tt.points),
				)
			}
		})
	}
}

func TestReadFinalMetricSnapshotInvalid(t *testing.T) {
	t.Parallel()

	point := hostEvidenceTestMetric(
		"flow.active", "tcp", 0, "", "", false,
	)

	oversized := make([]string, maxFinalMetricPoints+1)
	for i := range oversized {
		oversized[i] = point
	}

	tests := map[string]string{
		"missing snapshot": `{}`,
		"null snapshot":    `{"snapshot":null}`,
		"array snapshot":   `{"snapshot":[]}`,
		"missing schema": `{"snapshot":{
			"service":"hyperv-connect","metrics":[]}}`,
		"wrong schema": `{"snapshot":{
			"schemaVersion":2,
			"service":"hyperv-connect","metrics":[]}}`,
		"string schema": `{"snapshot":{
			"schemaVersion":"1",
			"service":"hyperv-connect","metrics":[]}}`,
		"fractional schema": `{"snapshot":{
			"schemaVersion":1.0,
			"service":"hyperv-connect","metrics":[]}}`,
		"missing service": `{"snapshot":{
			"schemaVersion":1,"metrics":[]}}`,
		"wrong service": `{"snapshot":{
			"schemaVersion":1,
			"service":"another-service","metrics":[]}}`,
		"missing metrics": `{"snapshot":{
			"schemaVersion":1,"service":"hyperv-connect"}}`,
		"null metrics": `{"snapshot":{
			"schemaVersion":1,
			"service":"hyperv-connect","metrics":null}}`,
		"object metrics": `{"snapshot":{
			"schemaVersion":1,
			"service":"hyperv-connect","metrics":{}}}`,
		"non-object point": `{"snapshot":{
			"schemaVersion":1,
			"service":"hyperv-connect","metrics":[42]}}`,
		"oversized collection": `{"snapshot":{
			"schemaVersion":1,"service":"hyperv-connect",` +
			`"metrics":[` + strings.Join(oversized, ",") + `]}}`,
	}

	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			record := decodeHostEvidenceTestRecord(
				t, strings.ReplaceAll(input, "\n", ""),
			)

			_, err := readFinalMetricSnapshot(record)
			if !errors.Is(err, errInvalidFinalMetricSnapshot) {
				t.Fatalf("error = %v, want %v",
					err, errInvalidFinalMetricSnapshot)
			}
		})
	}
}

func TestFinalMetricSnapshotSum(t *testing.T) {
	t.Parallel()

	snapshot := finalMetricTestSnapshot(t,
		hostEvidenceTestMetric(
			"flow.active", "tcp", 0, "", "", false,
		),
		hostEvidenceTestMetric(
			"flow.active", "udp", 1, "", "", false,
		),
		hostEvidenceTestMetric(
			"flow.completed", "tcp", 7,
			"outcome", "success", true,
		),
		hostEvidenceTestMetric(
			"flow.completed", "tcp", 3,
			"outcome", "cancelled", true,
		),
		hostEvidenceTestMetric(
			"flow.bytes", "udp", math.MaxUint64,
			"direction", "outbound", true,
		),
	)

	tests := []struct {
		metric         string
		protocol       string
		dimension      string
		dimensionValue string
		monotonic      bool
		want           uint64
	}{
		{"flow.active", "tcp", "", "", false, 0},
		{"flow.active", "udp", "", "", false, 1},
		{"flow.completed", "tcp", "outcome", "success", true, 7},
		{"flow.completed", "tcp", "outcome", "cancelled", true, 3},
		{"flow.bytes", "udp", "direction", "outbound", true, math.MaxUint64},
	}

	for _, tt := range tests {
		t.Run(tt.metric+"/"+tt.protocol+"/"+tt.dimensionValue,
			func(t *testing.T) {
				got, err := snapshot.sum(
					tt.metric,
					tt.protocol,
					tt.dimension,
					tt.dimensionValue,
					tt.monotonic,
				)
				if err != nil || got != tt.want {
					t.Fatalf(
						"sum() = (%d, %v), want (%d, nil)",
						got, err, tt.want,
					)
				}
			})
	}
}

func TestFinalMetricSnapshotOptionalSum(t *testing.T) {
	t.Parallel()

	snapshot := finalMetricTestSnapshot(t,
		hostEvidenceTestMetric(
			"flow.active", "tcp", 0, "", "", false,
		),
	)

	value, found, err := snapshot.findSum(
		"flow.active", "tcp", "", "", false,
	)
	if err != nil || !found || value != 0 {
		t.Fatalf("existing zero counter = (%d, %t, %v)",
			value, found, err)
	}

	value, found, err = snapshot.findSum(
		"flow.active", "udp", "", "", false,
	)
	if err != nil || found || value != 0 {
		t.Fatalf("missing counter = (%d, %t, %v)",
			value, found, err)
	}

	_, err = snapshot.sum("flow.active", "udp", "", "", false)
	if !errors.Is(err, errInvalidFinalMetricSum) {
		t.Fatalf("required missing counter error = %v, want %v",
			err, errInvalidFinalMetricSum)
	}
}

func TestFinalMetricSnapshotInvalidSum(t *testing.T) {
	t.Parallel()

	valid := hostEvidenceTestMetric(
		"flow.completed", "tcp", 7, "outcome", "success", true,
	)

	tests := map[string][]string{
		"missing metric":   {},
		"duplicate metric": {valid, valid},
		"wrong point type": {
			strings.Replace(valid, `"type":"sum"`, `"type":"gauge"`, 1),
		},
		"wrong temporality": {
			strings.Replace(valid, `"cumulative"`, `"delta"`, 1),
		},
		"wrong monotonic flag": {
			strings.Replace(valid, `"monotonic":true`, `"monotonic":false`, 1),
		},
		"string monotonic flag": {
			strings.Replace(valid, `"monotonic":true`, `"monotonic":"true"`, 1),
		},
		"additional attribute": {
			strings.Replace(
				valid,
				`"outcome":"success"`,
				`"outcome":"success","unexpected":true`,
				1,
			),
		},
		"wrong protocol": {
			strings.Replace(valid, `"protocol":"tcp"`, `"protocol":"udp"`, 1),
		},
		"wrong dimension": {
			strings.Replace(valid, `"outcome":"success"`, `"reason":"success"`, 1),
		},
		"wrong dimension value": {
			strings.Replace(valid, `"outcome":"success"`, `"outcome":"cancelled"`, 1),
		},
		"negative value": {
			strings.Replace(valid, `"value":7`, `"value":-1`, 1),
		},
		"fractional value": {
			strings.Replace(valid, `"value":7`, `"value":7.5`, 1),
		},
		"exponential value": {
			strings.Replace(valid, `"value":7`, `"value":7e0`, 1),
		},
		"string value": {
			strings.Replace(valid, `"value":7`, `"value":"7"`, 1),
		},
		"null value": {
			strings.Replace(valid, `"value":7`, `"value":null`, 1),
		},
		"overflowing value": {
			strings.Replace(
				valid,
				`"value":7`,
				`"value":18446744073709551616`,
				1,
			),
		},
	}

	for name, points := range tests {
		t.Run(name, func(t *testing.T) {
			if name != "missing metric" &&
				name != "duplicate metric" &&
				len(points) == 1 && points[0] == valid {
				t.Fatal("test mutation did not change metric point")
			}

			snapshot := finalMetricTestSnapshot(t, points...)

			_, err := snapshot.sum(
				"flow.completed",
				"tcp",
				"outcome",
				"success",
				true,
			)

			if !errors.Is(err, errInvalidFinalMetricSum) {
				t.Fatalf("sum() error = %v, want %v",
					err, errInvalidFinalMetricSum)
			}
		})
	}
}

func finalMetricTestSnapshot(
	t *testing.T,
	points ...string,
) finalMetricSnapshot {
	t.Helper()

	record := decodeHostEvidenceTestRecord(
		t,
		hostEvidenceTestMetricEvent(1, "shutdown", points...),
	)

	snapshot, err := readFinalMetricSnapshot(record)
	if err != nil {
		t.Fatalf("readFinalMetricSnapshot() failed: %v", err)
	}

	return snapshot
}
