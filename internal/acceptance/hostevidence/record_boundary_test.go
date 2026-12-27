package hostevidence

import (
	"errors"
	"strings"
	"testing"
)

func TestDecodeHostRecordRuntimeRange(t *testing.T) {
	for _, tt := range []struct {
		name  string
		value string
		valid bool
	}{
		{"maximum", "18446744073709551615", true},
		{"overflow", "18446744073709551616", false},
		{"exponent", "1e2", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fields := strings.Replace(
				testHostScope,
				`"runtime.id":1`,
				`"runtime.id":`+tt.value,
				1,
			)

			record := decodeHostEvidenceTestRecord(
				t,
				hostEvidenceTestRecord("runtime.started", "INFO", fields),
			)

			decoded, err := decodeHostRecord(record)

			if tt.valid {
				if err != nil || decoded.runtimeID != ^uint64(0) {
					t.Fatalf("maximum runtime identity rejected: %v", err)
				}
			} else if !errors.Is(err, errInvalidHostRecord) {
				t.Fatalf("invalid runtime identity error = %v", err)
			}
		})
	}
}

func TestDecodeHostRecordReferenceBoundaries(t *testing.T) {
	for _, value := range []string{
		strings.Repeat("a", 31),
		strings.Repeat("a", 33),
		strings.Repeat("g", 32),
		strings.Repeat("0", 31) + "-",
	} {
		data := strings.Replace(
			hostEvidenceTestRecord("host.started", "INFO", ""),
			testHostInstanceID,
			value,
			1,
		)

		record := decodeHostEvidenceTestRecord(t, data)

		if _, err := decodeHostRecord(record); !errors.Is(
			err,
			errInvalidHostRecord,
		) {
			t.Fatalf("invalid reference accepted: %v", err)
		}
	}
}

func TestVisitHostRecordsHostOnly(t *testing.T) {
	snapshot := hostEvidenceTestSnapshot(
		t,
		hostEvidenceTestRecord("host.started", "INFO", ""),
		hostEvidenceTestRecord("host.waiting", "INFO", ""),
	)

	identity, err := visitHostRecords(
		snapshot,
		func(hostRecord) error { return nil },
	)

	if err != nil {
		t.Fatal(err)
	}

	if identity.instanceID != testHostInstanceID ||
		identity.vmID != "" {
		t.Fatal("host-only record stream returned unexpected identity")
	}
}
