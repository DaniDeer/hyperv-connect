package evidence

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestReadFinalSnapshotCompleteRecords(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{"single record", "{}\n"},
		{"multiple records", "{\"one\":1}\n{\"two\":2}\n"},
		{"CRLF records", "{}\r\n{}\r\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := strings.NewReader(tt.data)

			snapshot, err := readFinalSnapshot(
				reader,
				int64(len(tt.data)),
			)
			if err != nil {
				t.Fatal(err)
			}

			if string(snapshot.complete) != tt.data {
				t.Fatal("complete final evidence was not preserved")
			}
		})
	}
}

func TestReadFinalSnapshotInvalidContent(t *testing.T) {
	tests := []struct {
		name string
		data string
		size int64
		want error
	}{
		{"empty", "", 0, ErrEmptyFinalSnapshot},
		{"partial", "{}", 2, ErrIncompleteFinalSnapshot},
		{"partial tail", "{}\n{", 4, ErrIncompleteFinalSnapshot},
		{"truncated", "{}\n", 4, ErrEvidenceTruncated},
		{"negative size", "", -1, ErrInvalidSnapshotSize},
		{"oversized", "", MaxSnapshotBytes + 1, ErrInvalidSnapshotSize},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snapshot, err := readFinalSnapshot(
				strings.NewReader(tt.data),
				tt.size,
			)

			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}

			if len(snapshot.complete) != 0 {
				t.Fatal("invalid final snapshot returned content")
			}
		})
	}
}

func TestReadFinalSnapshotSizeBoundary(t *testing.T) {
	data := bytes.Repeat([]byte{'x'}, MaxSnapshotBytes)
	data[len(data)-1] = '\n'

	snapshot, err := readFinalSnapshot(
		bytes.NewReader(data),
		int64(len(data)),
	)

	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(snapshot.complete, data) {
		t.Fatal("maximum-sized snapshot was not preserved")
	}
}

func TestReadFinalSnapshotBoundedConsumption(t *testing.T) {
	reader := strings.NewReader("{}\n{\"remaining\":true}\n")

	snapshot, err := readFinalSnapshot(reader, 3)
	if err != nil {
		t.Fatal(err)
	}

	if string(snapshot.complete) != "{}\n" ||
		reader.Len() != len("{\"remaining\":true}\n") {
		t.Fatal("snapshot consumed bytes beyond the captured boundary")
	}
}

func TestReadFinalSnapshotFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host.jsonl")
	data := "{\"msg\":\"host.stopped\"}\n"

	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	snapshot, err := ReadFinalSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}

	if string(snapshot.complete) != data {
		t.Fatal("final evidence file contents not preserved")
	}
}

func TestReadFinalSnapshotInvalidFiles(t *testing.T) {
	directory := t.TempDir()

	empty := filepath.Join(directory, "empty.jsonl")
	partial := filepath.Join(directory, "partial.jsonl")
	large := filepath.Join(directory, "large.jsonl")

	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(partial, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(large, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Truncate(large, MaxSnapshotBytes+1); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		path string
		want error
	}{
		{"missing", filepath.Join(directory, "missing"), ErrEvidenceUnavailable},
		{"directory", directory, ErrEvidenceUnavailable},
		{"relative", "relative.jsonl", ErrInvalidEvidencePath},
		{"empty", empty, ErrEmptyFinalSnapshot},
		{"partial", partial, ErrIncompleteFinalSnapshot},
		{"oversized", large, ErrInvalidSnapshotSize},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snapshot, err := ReadFinalSnapshot(tt.path)

			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}

			if len(snapshot.complete) != 0 {
				t.Fatal("invalid evidence file returned content")
			}
		})
	}
}

func TestReadFinalSnapshotSymbolicLink(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "host.jsonl")
	link := filepath.Join(directory, "linked.jsonl")

	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(path, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symbolic links unavailable: %v", err)
		}

		t.Fatal(err)
	}

	snapshot, err := ReadFinalSnapshot(link)

	if !errors.Is(err, ErrEvidenceUnavailable) {
		t.Fatalf("error = %v, want unavailable evidence", err)
	}

	if len(snapshot.complete) != 0 {
		t.Fatal("symbolic link returned evidence")
	}
}

func TestReadFinalSnapshotChangedDuringObservation(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*os.File) error
		want   error
	}{
		{
			name: "append",
			mutate: func(file *os.File) error {
				_, err := file.WriteString("{}\n")
				return err
			},
			want: ErrEvidenceChanged,
		},
		{
			name: "truncate",
			mutate: func(file *os.File) error {
				return file.Truncate(0)
			},
			want: ErrEvidenceTruncated,
		},
		{
			name: "same-size rewrite",
			mutate: func(file *os.File) error {
				if _, err := file.WriteAt([]byte("[]\n"), 0); err != nil {
					return err
				}

				stamp := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

				return os.Chtimes(file.Name(), stamp, stamp)
			},
			want: ErrEvidenceChanged,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file, err := os.CreateTemp(t.TempDir(), "final-*.jsonl")
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				if err := file.Close(); err != nil {
					t.Error(err)
				}
			})

			if _, err := file.WriteString("{}\n"); err != nil {
				t.Fatal(err)
			}

			stamp := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

			if err := os.Chtimes(file.Name(), stamp, stamp); err != nil {
				t.Fatal(err)
			}

			snapshot, err := readFinalSnapshotWith(
				file.Name(),
				func(reader io.Reader, size int64) (Snapshot, error) {
					observed, err := readFinalSnapshot(reader, size)
					if err != nil {
						return Snapshot{}, err
					}

					if err := tt.mutate(file); err != nil {
						t.Fatal(err)
					}

					return observed, nil
				},
			)

			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}

			if len(snapshot.complete) != 0 {
				t.Fatal("changed final evidence returned content")
			}
		})
	}
}

func TestReadFinalSnapshotReplacedDuringObservation(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "host.jsonl")
	original := filepath.Join(directory, "original.jsonl")
	data := []byte("{}\n")

	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	snapshot, err := readFinalSnapshotWith(
		path,
		func(reader io.Reader, size int64) (Snapshot, error) {
			observed, err := readFinalSnapshot(reader, size)
			if err != nil {
				return Snapshot{}, err
			}

			if err := os.Rename(path, original); err != nil {
				if runtime.GOOS == "windows" {
					t.Skipf("open file rename unavailable: %v", err)
				}

				t.Fatal(err)
			}

			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}

			return observed, nil
		},
	)

	if !errors.Is(err, ErrEvidenceChanged) {
		t.Fatalf("error = %v, want changed evidence", err)
	}

	if len(snapshot.complete) != 0 {
		t.Fatal("replaced evidence returned content")
	}
}

func TestReadFinalSnapshotObservationFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host.jsonl")

	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	synthetic := errors.New("synthetic observation failure")

	snapshot, err := readFinalSnapshotWith(
		path,
		func(_ io.Reader, _ int64) (Snapshot, error) {
			return Snapshot{complete: []byte("{}\n")}, synthetic
		},
	)

	if !errors.Is(err, synthetic) {
		t.Fatalf("error = %v, want %v", err, synthetic)
	}

	if len(snapshot.complete) != 0 {
		t.Fatal("failed observation published partial evidence")
	}
}
