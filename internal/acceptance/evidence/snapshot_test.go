package evidence

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"
)

func TestReadSnapshotCompleteRecords(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"empty", "", ""},
		{"incomplete", `{"msg":"host.started"}`, ""},
		{"complete", "{\"msg\":\"host.started\"}\n", "{\"msg\":\"host.started\"}\n"},
		{"multiple", "first\nsecond\n", "first\nsecond\n"},
		{"partial trailer", "first\nsecond\npartial", "first\nsecond\n"},
		{"CRLF", "first\r\nsecond\r\npartial", "first\r\nsecond\r\n"},
		{"invalid JSON deferred", "not-json\n", "not-json\n"},
		{"invalid UTF-8 deferred", "\xff\n", "\xff\n"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			snapshot, err := readSnapshot(
				strings.NewReader(test.input),
				int64(len(test.input)),
			)
			if err != nil {
				t.Fatalf("readSnapshot() failed: %v", err)
			}

			if string(snapshot.complete) != test.want {
				t.Fatalf(
					"complete = %q, want %q",
					snapshot.complete,
					test.want,
				)
			}
		})
	}
}

func TestReadSnapshotBoundedConsumption(t *testing.T) {
	source := strings.NewReader("first\nsecond\n")

	snapshot, err := readSnapshot(source, 6)
	if err != nil {
		t.Fatalf("readSnapshot() failed: %v", err)
	}

	if string(snapshot.complete) != "first\n" {
		t.Fatal("snapshot consumed evidence beyond captured size")
	}

	if source.Len() != len("second\n") {
		t.Fatal("source consumed beyond captured snapshot boundary")
	}
}

func TestReadSnapshotSizeLimit(t *testing.T) {
	input := bytes.Repeat(
		[]byte{'x'},
		MaxSnapshotBytes,
	)
	input[len(input)-1] = '\n'

	snapshot, err := readSnapshot(
		bytes.NewReader(input),
		int64(len(input)),
	)
	if err != nil {
		t.Fatalf("maximum-sized snapshot failed: %v", err)
	}

	if !bytes.Equal(snapshot.complete, input) {
		t.Fatal("maximum-sized content changed")
	}

	for _, size := range []int64{
		-1,
		MaxSnapshotBytes + 1,
	} {
		source := strings.NewReader("unconsumed")

		snapshot, err := readSnapshot(source, size)
		if !errors.Is(err, ErrInvalidSnapshotSize) {
			t.Errorf(
				"size %d: error = %v, want %v",
				size,
				err,
				ErrInvalidSnapshotSize,
			)
		}

		if len(snapshot.complete) != 0 ||
			source.Len() != len("unconsumed") {
			t.Fatal("invalid size consumed or returned evidence")
		}
	}
}

func TestReadSnapshotReadFailure(t *testing.T) {
	tests := []struct {
		name   string
		source interface {
			Read([]byte) (int, error)
		}
		size int64
		want error
	}{
		{
			"truncated",
			strings.NewReader("partial"),
			20,
			ErrEvidenceTruncated,
		},
		{
			"read failure",
			iotest.ErrReader(errors.New("synthetic read failure")),
			20,
			ErrEvidenceReadFailed,
		},
		{
			"missing reader",
			nil,
			1,
			ErrEvidenceReadFailed,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			snapshot, err := readSnapshot(
				test.source,
				test.size,
			)

			if !errors.Is(err, test.want) {
				t.Errorf(
					"error = %v, want %v",
					err,
					test.want,
				)
			}

			if len(snapshot.complete) != 0 {
				t.Fatal("partial evidence returned after read failure")
			}
		})
	}
}

func TestReadLiveSnapshotValid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host.jsonl")

	missing, err := ReadLiveSnapshot(path)
	if err != nil {
		t.Fatalf("missing evidence failed: %v", err)
	}

	if len(missing.complete) != 0 {
		t.Fatal("missing evidence returned content")
	}

	file, err := os.OpenFile(
		path,
		os.O_CREATE|os.O_EXCL|os.O_WRONLY,
		0o600,
	) // #nosec G304 -- Test-owned temporary evidence path.
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	}()

	for _, test := range []struct {
		append string
		want   string
	}{
		{"", ""},
		{"first\npartial", "first\n"},
		{"-complete\nnext", "first\npartial-complete\n"},
	} {
		if _, err := file.WriteString(test.append); err != nil {
			t.Fatal(err)
		}

		snapshot, err := ReadLiveSnapshot(path)
		if err != nil {
			t.Fatalf("ReadLiveSnapshot() failed: %v", err)
		}

		if string(snapshot.complete) != test.want {
			t.Fatalf(
				"complete = %q, want %q",
				snapshot.complete,
				test.want,
			)
		}
	}
}

func TestReadLiveSnapshotInvalid(t *testing.T) {
	directory := t.TempDir()

	for _, test := range []struct {
		path string
		want error
	}{
		{"", ErrInvalidEvidencePath},
		{"relative.jsonl", ErrInvalidEvidencePath},
		{directory, ErrEvidenceUnavailable},
	} {
		snapshot, err := ReadLiveSnapshot(test.path)

		if !errors.Is(err, test.want) {
			t.Errorf("error = %v, want %v", err, test.want)
		}

		if len(snapshot.complete) != 0 {
			t.Fatal("invalid destination returned evidence")
		}
	}
}

func TestReadLiveSnapshotSymbolicLink(t *testing.T) {
	directory := t.TempDir()

	target := filepath.Join(directory, "target.jsonl")
	alias := filepath.Join(directory, "alias.jsonl")

	if err := os.WriteFile(
		target,
		[]byte("record\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(target, alias); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symbolic link creation unavailable: %v", err)
		}

		t.Fatal(err)
	}

	snapshot, err := ReadLiveSnapshot(alias)

	if !errors.Is(err, ErrEvidenceUnavailable) {
		t.Errorf("error = %v, want %v", err, ErrEvidenceUnavailable)
	}

	if len(snapshot.complete) != 0 {
		t.Fatal("symbolic link returned evidence")
	}
}

func TestReadLiveSnapshotOversized(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oversized.jsonl")

	file, err := os.Create(path) // #nosec G304 -- Test-owned temporary evidence path.
	if err != nil {
		t.Fatal(err)
	}

	truncateErr := file.Truncate(MaxSnapshotBytes + 1)
	closeErr := file.Close()

	if truncateErr != nil {
		t.Fatal(truncateErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}

	snapshot, err := ReadLiveSnapshot(path)

	if !errors.Is(err, ErrInvalidSnapshotSize) {
		t.Errorf("error = %v, want %v", err, ErrInvalidSnapshotSize)
	}

	if len(snapshot.complete) != 0 {
		t.Fatal("oversized file returned evidence")
	}
}
