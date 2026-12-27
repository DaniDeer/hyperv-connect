package evidence

import (
	"errors"
	"io"
)

var (
	ErrEmptyFinalSnapshot = errors.New(
		"acceptance evidence: empty final snapshot",
	)
	ErrIncompleteFinalSnapshot = errors.New(
		"acceptance evidence: incomplete final snapshot",
	)
)

// ReadFinalSnapshot observes a nonempty, complete evidence file.
// Unlike live evidence, final evidence must not change during observation.
func ReadFinalSnapshot(path string) (Snapshot, error) {
	return readFinalSnapshotWith(path, readFinalSnapshot)
}

func readFinalSnapshotWith(
	path string,
	observe func(io.Reader, int64) (Snapshot, error),
) (Snapshot, error) {
	return readEvidenceSnapshotWith(path, observe, true)
}

func readFinalSnapshot(source io.Reader, size int64) (Snapshot, error) {
	snapshot, err := readSnapshot(source, size)
	if err != nil {
		return Snapshot{}, err
	}

	if size == 0 {
		return Snapshot{}, ErrEmptyFinalSnapshot
	}

	// The shared bounded reader identifies complete records. Final evidence
	// must account for every captured byte, including the final newline.
	if int64(len(snapshot.complete)) != size {
		return Snapshot{}, ErrIncompleteFinalSnapshot
	}

	return snapshot, nil
}
