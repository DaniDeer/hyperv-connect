package artifact

import (
	"crypto/sha256"
	"errors"
	"io"
)

var errArtifactReadFailure = errors.New(
	"artifact verification: artifact read failed",
)

// calculateArtifactDigest calculates the SHA-256 digest
// of an artifact using incremental reads.
//
// Reader ownership remains with the caller.
// No partial digest is returned on failure.
func calculateArtifactDigest(reader io.Reader) ([sha256.Size]byte, error) {
	if reader == nil {
		return [sha256.Size]byte{}, errArtifactReadFailure
	}

	hasher := sha256.New()

	if _, err := io.Copy(hasher, reader); err != nil {
		return [sha256.Size]byte{}, errArtifactReadFailure
	}

	var digest [sha256.Size]byte

	copy(digest[:], hasher.Sum(nil))

	return digest, nil
}
