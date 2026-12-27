package evidence

import (
	"crypto/sha256"
	"errors"
	"testing"
)

func TestRecordDigestWithoutEquivalent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		first   string
		second  string
		exclude []string
	}{
		{
			name:   "identical records",
			first:  `{"message":"example","value":42}`,
			second: `{"message":"example","value":42}`,
		},
		{
			name:   "different field order",
			first:  `{"message":"example","value":42}`,
			second: `{"value":42,"message":"example"}`,
		},
		{
			name:   "different nested field order",
			first:  `{"snapshot":{"a":1,"b":2}}`,
			second: `{"snapshot":{"b":2,"a":1}}`,
		},
		{
			name:    "different excluded timestamps",
			first:   `{"time":"first","value":42}`,
			second:  `{"value":42,"time":"second"}`,
			exclude: []string{"time"},
		},
		{
			name:    "multiple excluded fields",
			first:   `{"time":"first","ignored":1,"value":42}`,
			second:  `{"ignored":2,"value":42,"time":"second"}`,
			exclude: []string{"time", "ignored"},
		},
		{
			name:    "missing excluded field",
			first:   `{"time":"first","value":42}`,
			second:  `{"value":42}`,
			exclude: []string{"time"},
		},
		{
			name:    "duplicate excluded field",
			first:   `{"time":"first","value":42}`,
			second:  `{"value":42}`,
			exclude: []string{"time", "time"},
		},
		{
			name:   "maximum exact integer",
			first:  `{"value":18446744073709551615,"name":"metric"}`,
			second: `{"name":"metric","value":18446744073709551615}`,
		},
		{
			name:   "equivalent string escaping",
			first:  `{"value":"\u0061"}`,
			second: `{"value":"a"}`,
		},
		{
			name:   "empty objects",
			first:  `{}`,
			second: `{}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			first := recordTestDigest(t, tt.first, tt.exclude...)
			second := recordTestDigest(t, tt.second, tt.exclude...)

			if first != second {
				t.Fatal("equivalent records produced different digests")
			}

			if first == ([sha256.Size]byte{}) {
				t.Fatal("record digest is empty")
			}
		})
	}
}

func TestRecordDigestWithoutDifferent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		first  string
		second string
	}{
		{
			name:   "different integer values",
			first:  `{"value":18446744073709551615}`,
			second: `{"value":18446744073709551614}`,
		},
		{
			name:   "different numeric representation",
			first:  `{"value":1}`,
			second: `{"value":1.0}`,
		},
		{
			name:   "different array order",
			first:  `{"values":[1,2,3]}`,
			second: `{"values":[3,2,1]}`,
		},
		{
			name:   "nested time remains significant",
			first:  `{"time":"root","nested":{"time":"first"}}`,
			second: `{"time":"root","nested":{"time":"second"}}`,
		},
		{
			name:   "case-sensitive field names",
			first:  `{"Time":"first"}`,
			second: `{"Time":"second"}`,
		},
		{
			name:   "null versus missing",
			first:  `{"value":null}`,
			second: `{}`,
		},
		{
			name:   "integer versus string",
			first:  `{"value":42}`,
			second: `{"value":"42"}`,
		},
		{
			name:   "true versus false",
			first:  `{"value":true}`,
			second: `{"value":false}`,
		},
		{
			name:   "object versus array",
			first:  `{"value":{}}`,
			second: `{"value":[]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			first := recordTestDigest(t, tt.first, "time")
			second := recordTestDigest(t, tt.second, "time")

			if first == second {
				t.Fatal("different records produced identical digests")
			}
		})
	}
}

func TestRecordDigestWithoutPreservesRecord(t *testing.T) {
	t.Parallel()

	record, err := decodeRecord(
		[]byte(`{"time":"original","value":42}`),
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := record.DigestWithout("time"); err != nil {
		t.Fatal(err)
	}

	if value, ok := record.String("time"); !ok || value != "original" {
		t.Fatal("digest calculation modified the original record")
	}

	if record.FieldCount() != 2 {
		t.Fatal("digest calculation modified the original field count")
	}
}

func TestRecordDigestWithoutZeroValue(t *testing.T) {
	t.Parallel()

	var record Record

	digest, err := record.DigestWithout("time")
	if err != nil {
		t.Fatal(err)
	}

	expected := recordTestDigest(t, `{}`, "time")

	if digest != expected {
		t.Fatal("zero record differs from an empty object")
	}
}

func TestRecordDigestWithoutInvalid(t *testing.T) {
	t.Parallel()

	record := Record{
		fields: map[string]any{
			"invalid": make(chan int),
		},
	}

	digest, err := record.DigestWithout()

	if digest != ([sha256.Size]byte{}) ||
		!errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("DigestWithout() error = %v, want %v",
			err, ErrInvalidRecord)
	}
}

func recordTestDigest(
	t *testing.T,
	input string,
	exclude ...string,
) [sha256.Size]byte {
	t.Helper()

	record, err := decodeRecord([]byte(input))
	if err != nil {
		t.Fatalf("decodeRecord() failed: %v", err)
	}

	digest, err := record.DigestWithout(exclude...)
	if err != nil {
		t.Fatalf("DigestWithout() failed: %v", err)
	}

	return digest
}
