package evidence

import "io"

// ReadFinalText returns complete bounded final text evidence.
//
// The returned string preserves the observed bytes. Interpretation
// and semantic validation belong to the consuming evidence contract.
func ReadFinalText(path string, maxBytes int64) (string, error) {
	if maxBytes <= 0 || maxBytes > MaxSnapshotBytes {
		return "", ErrInvalidSnapshotSize
	}

	snapshot, err := readFinalSnapshotWith(
		path,
		func(source io.Reader, size int64) (Snapshot, error) {
			if size > maxBytes {
				return Snapshot{}, ErrInvalidSnapshotSize
			}

			return readFinalSnapshot(source, size)
		},
	)
	if err != nil {
		return "", err
	}

	return string(snapshot.complete), nil
}
