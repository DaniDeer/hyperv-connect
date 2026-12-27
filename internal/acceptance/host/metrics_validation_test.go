package host

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestHostMetricSnapshotMalformedAttributes(t *testing.T) {
	tests := []struct {
		name string
		old  string
		new  string
	}{
		{
			"missing attributes",
			`"attributes":{"protocol":"tcp"}`,
			`"other":{"protocol":"tcp"}`,
		},
		{
			"invalid attributes",
			`"attributes":{"protocol":"tcp"}`,
			`"attributes":[]`,
		},
		{
			"missing protocol",
			`"protocol":"tcp"`,
			`"other":"tcp"`,
		},
		{
			"invalid protocol",
			`"protocol":"tcp"`,
			`"protocol":1`,
		},
		{
			"blank protocol",
			`"protocol":"tcp"`,
			`"protocol":""`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := strings.Replace(
				hostMetricTestRecord,
				tt.old,
				tt.new,
				1,
			)

			record := decodeHostMetricTestRecord(t, data)
			snapshot, err := readHostMetricSnapshot(record)
			if err != nil {
				t.Fatal(err)
			}

			value, found, err := snapshot.flowCounter(
				"tcp", "active", "",
			)

			if !errors.Is(err, errInvalidHostMetricEvidence) ||
				value != 0 || found {
				t.Fatalf("malformed metric accepted: %d, %t, %v", value, found, err)
			}
		})
	}
}

func TestHostMetricSnapshotMalformedReason(t *testing.T) {
	for _, replacement := range []string{
		`"other":"capacity"`,
		`"reason":42`,
		`"reason":""`,
	} {
		data := strings.Replace(
			hostMetricTestRecord,
			`"reason":"capacity"`,
			replacement,
			1,
		)

		record := decodeHostMetricTestRecord(t, data)
		snapshot, err := readHostMetricSnapshot(record)
		if err != nil {
			t.Fatal(err)
		}

		value, found, err := snapshot.flowCounter(
			"tcp", "rejections", "capacity",
		)

		if !errors.Is(err, errInvalidHostMetricEvidence) ||
			value != 0 || found {
			t.Fatalf("malformed reason accepted: %d, %t, %v", value, found, err)
		}
	}
}

func TestHostMetricSnapshotEmptyMetrics(t *testing.T) {
	data := strings.Replace(
		hostMetricTestRecord,
		hostMetricTestRecord[strings.Index(hostMetricTestRecord, `"metrics":[`):strings.LastIndex(hostMetricTestRecord, "]")+1],
		`"metrics":[]`,
		1,
	)

	record := decodeHostMetricTestRecord(t, data)
	snapshot, err := readHostMetricSnapshot(record)
	if err != nil {
		t.Fatal(err)
	}

	value, found, err := snapshot.flowCounter("tcp", "active", "")

	if err != nil || found || value != 0 {
		t.Fatalf("missing counter = %d, %t, %v", value, found, err)
	}
}

func TestHostMetricSnapshotMissingClock(t *testing.T) {
	snapshot := hostMetricSnapshot{timestamp: time.Now()}

	if snapshot.fresh(time.Time{}) {
		t.Fatal("snapshot accepted without an observation clock")
	}
}
