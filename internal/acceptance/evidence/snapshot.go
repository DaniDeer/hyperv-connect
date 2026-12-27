// Package evidence provides bounded acceptance evidence observation.
package evidence

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// MaxSnapshotBytes bounds the size of one evidence snapshot.
const MaxSnapshotBytes = 16 * 1024 * 1024

var (
	ErrInvalidEvidencePath = errors.New(
		"acceptance evidence: invalid evidence path",
	)
	ErrEvidenceUnavailable = errors.New(
		"acceptance evidence: evidence unavailable",
	)
	ErrInvalidSnapshotSize = errors.New(
		"acceptance evidence: invalid snapshot size",
	)
	ErrEvidenceReadFailed = errors.New(
		"acceptance evidence: evidence read failed",
	)
	ErrEvidenceTruncated = errors.New(
		"acceptance evidence: evidence truncated",
	)
	ErrEvidenceChanged = errors.New(
		"acceptance evidence: evidence file changed",
	)
)

// Snapshot contains only complete newline-terminated evidence records.
type Snapshot struct {
	complete []byte
	source   os.FileInfo
}

// ReadLiveSnapshot observes the current contents of an evidence file.
// Missing evidence returns an empty snapshot.
func ReadLiveSnapshot(path string) (Snapshot, error) {
	return readLiveSnapshotWith(path, readSnapshot)
}

func readLiveSnapshotWith(
	path string,
	observe func(io.Reader, int64) (Snapshot, error),
) (Snapshot, error) {
	return readEvidenceSnapshotWith(path, observe, false)
}

// readEvidenceSnapshotWith owns bounded file acquisition and release.
//
// Live observations permit file growth. Final observations additionally
// require stable observed size and modification time.
func readEvidenceSnapshotWith(
	path string,
	observe func(io.Reader, int64) (Snapshot, error),
	requireStable bool,
) (snapshot Snapshot, err error) {
	if !filepath.IsAbs(path) ||
		filepath.Clean(path) != path ||
		strings.ContainsRune(path, 0) {
		return Snapshot{}, ErrInvalidEvidencePath
	}

	if observe == nil {
		return Snapshot{}, ErrEvidenceReadFailed
	}

	initial, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) && !requireStable {
		return Snapshot{}, nil
	}

	if err != nil || !initial.Mode().IsRegular() {
		return Snapshot{}, ErrEvidenceUnavailable
	}

	file, err := openEvidenceReadOnly(path)
	if err != nil {
		return Snapshot{}, ErrEvidenceUnavailable
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil && err == nil {
			snapshot = Snapshot{}
			err = ErrEvidenceReadFailed
		}
	}()

	opened, err := file.Stat()
	if err != nil {
		return Snapshot{}, ErrEvidenceReadFailed
	}

	if err := validateEvidenceObservation(
		initial, opened, requireStable,
	); err != nil {
		return Snapshot{}, err
	}

	snapshot, err = observe(file, opened.Size())
	if err != nil {
		return Snapshot{}, err
	}

	final, err := file.Stat()
	if err != nil {
		return Snapshot{}, ErrEvidenceReadFailed
	}

	if err := validateEvidenceObservation(
		opened, final, requireStable,
	); err != nil {
		return Snapshot{}, err
	}

	current, err := os.Lstat(path)
	if err != nil {
		return Snapshot{}, ErrEvidenceChanged
	}

	if err := validateEvidenceObservation(
		opened, current, requireStable,
	); err != nil {
		return Snapshot{}, err
	}

	snapshot.source = opened

	return snapshot, nil
}

func validateEvidenceObservation(
	first os.FileInfo,
	second os.FileInfo,
	requireStable bool,
) error {
	if !sameEvidenceFile(first, second) {
		return ErrEvidenceChanged
	}

	if second.Size() < first.Size() {
		return ErrEvidenceTruncated
	}

	if requireStable &&
		(second.Size() != first.Size() ||
			!second.ModTime().Equal(first.ModTime())) {
		return ErrEvidenceChanged
	}

	return nil
}

func sameEvidenceFile(first, second os.FileInfo) bool {
	return first != nil &&
		second != nil &&
		first.Mode().IsRegular() &&
		second.Mode().IsRegular() &&
		os.SameFile(first, second)
}

func readSnapshot(source io.Reader, size int64) (Snapshot, error) {
	if size < 0 || size > MaxSnapshotBytes {
		return Snapshot{}, ErrInvalidSnapshotSize
	}

	if source == nil {
		return Snapshot{}, ErrEvidenceReadFailed
	}

	if size == 0 {
		return Snapshot{}, nil
	}

	data := make([]byte, size)

	if _, err := io.ReadFull(source, data); err != nil {
		if errors.Is(err, io.EOF) ||
			errors.Is(err, io.ErrUnexpectedEOF) {
			return Snapshot{}, ErrEvidenceTruncated
		}

		return Snapshot{}, ErrEvidenceReadFailed
	}

	end := bytes.LastIndexByte(data, '\n') + 1
	if end == 0 {
		return Snapshot{}, nil
	}

	return Snapshot{
		complete: data[:end:end],
	}, nil
}
