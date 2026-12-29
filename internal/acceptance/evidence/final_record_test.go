package evidence

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFinalRecordTestFile(
	t *testing.T,
	content string,
) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "evidence.json")

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestReadFinalRecordValid(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{
			"without newline",
			`{"schemaVersion":1,"exitCode":0}`,
		},
		{
			"native newline",
			"{\"schemaVersion\":1,\"exitCode\":0}\n",
		},
		{
			"windows newline",
			"{\"schemaVersion\":1,\"exitCode\":0}\r\n",
		},
		{
			"formatted object",
			"{\n  \"schemaVersion\": 1,\n  \"exitCode\": 0\n}\n",
		},
		{
			"surrounding whitespace",
			" \t{\"schemaVersion\":1,\"exitCode\":0}\r\n ",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFinalRecordTestFile(t, tc.content)

			record, err := ReadFinalRecord(path, 1024)
			if err != nil {
				t.Fatal(err)
			}

			version, versionOK := record.Uint64("schemaVersion")
			exitCode, exitOK := record.Uint64("exitCode")

			if !versionOK || version != 1 ||
				!exitOK || exitCode != 0 ||
				record.FieldCount() != 2 {
				t.Fatal("record field identity was not preserved")
			}
		})
	}
}

func TestReadFinalRecordMalformed(t *testing.T) {
	for _, content := range []string{
		`{"schemaVersion":1`,
		`{"schemaVersion":1,"schemaVersion":2}`,
		`{"nested":{"value":1,"value":2}}`,
		`{"value":1}{"value":2}`,
		"{\"value\":1}\n{\"value\":2}\n",
		`{"value":1} trailing`,
		`null`,
		`[]`,
		`1`,
		`"value"`,
		" \t\r\n",
		"{\"value\":\"\xff\"}",
	} {
		t.Run(content, func(t *testing.T) {
			path := writeFinalRecordTestFile(t, content)

			record, err := ReadFinalRecord(path, 1024)

			if !errors.Is(err, ErrInvalidRecord) ||
				record.FieldCount() != 0 {
				t.Fatalf("malformed record accepted: %v", err)
			}
		})
	}
}

func TestReadFinalRecordSizeBoundary(t *testing.T) {
	content := `{"value":"` + strings.Repeat("x", 80) + `"}`
	path := writeFinalRecordTestFile(t, content)

	size := int64(len(content))

	record, err := ReadFinalRecord(path, size)

	if err != nil || record.FieldCount() != 1 {
		t.Fatalf("exact size boundary rejected: %v", err)
	}

	record, err = ReadFinalRecord(path, size-1)

	if !errors.Is(err, ErrInvalidSnapshotSize) ||
		record.FieldCount() != 0 {
		t.Fatalf("oversized record accepted: %v", err)
	}
}

func TestReadFinalRecordInvalidLimit(t *testing.T) {
	path := writeFinalRecordTestFile(t, `{}`)

	for _, limit := range []int64{
		-1,
		0,
		MaxSnapshotBytes + 1,
	} {
		record, err := ReadFinalRecord(path, limit)

		if !errors.Is(err, ErrInvalidSnapshotSize) ||
			record.FieldCount() != 0 {
			t.Fatalf("invalid size limit accepted: %v", err)
		}
	}
}

func TestReadFinalRecordUnavailable(t *testing.T) {
	directory := t.TempDir()

	tests := []struct {
		path string
		want error
	}{
		{
			"relative.json",
			ErrInvalidEvidencePath,
		},
		{
			filepath.Join(directory, "missing.json"),
			ErrEvidenceUnavailable,
		},
		{
			directory,
			ErrEvidenceUnavailable,
		},
		{
			writeFinalRecordTestFile(t, ""),
			ErrEmptyFinalSnapshot,
		},
	}

	for _, tc := range tests {
		record, err := ReadFinalRecord(tc.path, 1024)

		if !errors.Is(err, tc.want) ||
			record.FieldCount() != 0 {
			t.Fatalf("error = %v, want %v", err, tc.want)
		}
	}
}
