package evidence

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestReadFinalRecordBoundaryBoundedConsumption(t *testing.T) {
	const document = `{"value":7}`
	const remainder = `{"unobserved":true}`

	reader := strings.NewReader(document + remainder)
	size := int64(len(document))

	record, err := readFinalRecord(reader, size, size)

	value, ok := record.Uint64("value")

	if err != nil || !ok || value != 7 {
		t.Fatalf("bounded record observation failed: %v", err)
	}

	if reader.Len() != len(remainder) {
		t.Fatal("reader consumed bytes beyond the captured boundary")
	}
}

func TestReadFinalRecordBoundaryReaderFailure(t *testing.T) {
	tests := []struct {
		name   string
		reader io.Reader
		size   int64
		want   error
	}{
		{
			"missing reader",
			nil,
			3,
			ErrEvidenceReadFailed,
		},
		{
			"reader failure",
			finalEvidenceFailingReader{},
			3,
			ErrEvidenceReadFailed,
		},
		{
			"premature EOF",
			strings.NewReader(""),
			3,
			ErrEvidenceTruncated,
		},
		{
			"partial read",
			strings.NewReader("{}"),
			3,
			ErrEvidenceTruncated,
		},
		{
			"negative size",
			strings.NewReader("{}"),
			-1,
			ErrInvalidSnapshotSize,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			record, err := readFinalRecord(tc.reader, tc.size, 1024)

			if !errors.Is(err, tc.want) ||
				record.FieldCount() != 0 {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestReadFinalRecordBoundaryObserverFailure(t *testing.T) {
	path := writeFinalRecordTestFile(t, `{"value":1}`)
	expected := errors.New("synthetic observation failure")

	record, err := readFinalRecordWith(
		path,
		1024,
		func(reader io.Reader, size, limit int64) (Record, error) {
			observed, err := readFinalRecord(reader, size, limit)
			if err != nil {
				return Record{}, err
			}

			return observed, expected
		},
	)

	if !errors.Is(err, expected) || record.FieldCount() != 0 {
		t.Fatalf("failed observation exposed partial evidence: %v", err)
	}
}

func TestReadFinalRecordBoundaryMissingObserver(t *testing.T) {
	path := writeFinalRecordTestFile(t, `{"value":1}`)

	record, err := readFinalRecordWith(path, 1024, nil)

	if !errors.Is(err, ErrEvidenceReadFailed) ||
		record.FieldCount() != 0 {
		t.Fatalf("missing observer accepted: %v", err)
	}
}

func TestReadFinalRecordBoundarySymbolicLink(t *testing.T) {
	path := writeFinalRecordTestFile(t, `{"value":1}`)
	link := filepath.Join(t.TempDir(), "linked.json")

	if err := os.Symlink(path, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symbolic links unavailable: %v", err)
		}

		t.Fatal(err)
	}

	record, err := ReadFinalRecord(link, 1024)

	if !errors.Is(err, ErrEvidenceUnavailable) ||
		record.FieldCount() != 0 {
		t.Fatalf("symbolic link accepted: %v", err)
	}
}

func TestReadFinalRecordBoundaryChangedDuringObservation(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    error
	}{
		{"growth", `{"value":12}`, ErrEvidenceChanged},
		{"truncated", `{}`, ErrEvidenceTruncated},
		{"same size rewrite", `{"value":2}`, ErrEvidenceChanged},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFinalRecordTestFile(t, `{"value":1}`)

			before := time.Date(
				2026, 12, 29, 10, 0, 0, 0, time.UTC,
			)

			if err := os.Chtimes(path, before, before); err != nil {
				t.Fatal(err)
			}

			record, err := readFinalRecordWith(
				path,
				1024,
				func(reader io.Reader, size, limit int64) (Record, error) {
					observed, err := readFinalRecord(reader, size, limit)
					if err != nil {
						return Record{}, err
					}

					if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
						t.Fatal(err)
					}

					after := before.Add(time.Hour)

					if err := os.Chtimes(path, after, after); err != nil {
						t.Fatal(err)
					}

					return observed, nil
				},
			)

			if !errors.Is(err, tc.want) ||
				record.FieldCount() != 0 {
				t.Fatalf("changed record accepted: %v, want %v", err, tc.want)
			}
		})
	}
}

func TestReadFinalRecordBoundaryReplacedDuringObservation(t *testing.T) {
	const content = `{"value":1}`

	path := writeFinalRecordTestFile(t, content)
	original := filepath.Join(filepath.Dir(path), "original.json")

	record, err := readFinalRecordWith(
		path,
		1024,
		func(reader io.Reader, size, limit int64) (Record, error) {
			observed, err := readFinalRecord(reader, size, limit)
			if err != nil {
				return Record{}, err
			}

			if err := os.Rename(path, original); err != nil {
				if runtime.GOOS == "windows" {
					t.Skipf("open file rename unavailable: %v", err)
				}

				t.Fatal(err)
			}

			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}

			return observed, nil
		},
	)

	if !errors.Is(err, ErrEvidenceChanged) ||
		record.FieldCount() != 0 {
		t.Fatalf("substituted record accepted: %v", err)
	}
}

func TestReadFinalRecordBoundaryMaximumLimit(t *testing.T) {
	path := writeFinalRecordTestFile(t, `{"value":1}`)

	record, err := ReadFinalRecord(path, MaxSnapshotBytes)

	if err != nil || record.FieldCount() != 1 {
		t.Fatalf("maximum permitted limit rejected: %v", err)
	}
}
