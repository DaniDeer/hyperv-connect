package evidence

import (
	"errors"
	"io"
)

// ReadFinalRecord observes one complete JSON object from a stable,
// regular evidence file within the caller's explicit size limit.
//
// Unlike newline-delimited evidence snapshots, an individual JSON
// object does not require a terminating newline.
func ReadFinalRecord(path string, maxBytes int64) (Record, error) {
	return readFinalRecordWith(path, maxBytes, readFinalRecord)
}

type finalRecordObserver func(io.Reader, int64, int64) (Record, error)

func readFinalRecordWith(
	path string,
	maxBytes int64,
	observe finalRecordObserver,
) (Record, error) {
	if maxBytes <= 0 || maxBytes > MaxSnapshotBytes {
		return Record{}, ErrInvalidSnapshotSize
	}

	if observe == nil {
		return Record{}, ErrEvidenceReadFailed
	}

	var record Record

	// Reuse the qualified stable file acquisition contract without
	// interpreting the individual JSON object as a JSONL snapshot.
	_, err := readEvidenceSnapshotWith(
		path,
		func(source io.Reader, size int64) (Snapshot, error) {
			var observationErr error

			record, observationErr = observe(source, size, maxBytes)

			return Snapshot{}, observationErr
		},
		true,
	)
	if err != nil {
		return Record{}, err
	}

	return record, nil
}

func readFinalRecord(
	source io.Reader,
	size int64,
	maxBytes int64,
) (Record, error) {
	if maxBytes <= 0 || maxBytes > MaxSnapshotBytes ||
		size < 0 || size > maxBytes {
		return Record{}, ErrInvalidSnapshotSize
	}

	if source == nil {
		return Record{}, ErrEvidenceReadFailed
	}

	if size == 0 {
		return Record{}, ErrEmptyFinalSnapshot
	}

	data := make([]byte, size)

	if _, err := io.ReadFull(source, data); err != nil {
		if errors.Is(err, io.EOF) ||
			errors.Is(err, io.ErrUnexpectedEOF) {
			return Record{}, ErrEvidenceTruncated
		}

		return Record{}, ErrEvidenceReadFailed
	}

	return decodeRecord(data)
}
