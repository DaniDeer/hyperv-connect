package artifact

import (
	"crypto/sha256"
	"errors"
	"io"
	"os"
)

var (
	errArtifactChecksumMismatch = errors.New(
		"artifact verification: artifact checksum mismatch",
	)

	errArtifactCloseFailure = errors.New(
		"artifact verification: artifact file close failed",
	)
)

// verifiedArtifact contains the independently observed
// identity of a successfully verified artifact.
type verifiedArtifact struct {
	filename string
	digest   [sha256.Size]byte
	info     os.FileInfo
}

type artifactDigestCalculator func(io.Reader) ([sha256.Size]byte, error)

type artifactFileCloser func(*os.File) error

// verifyArtifactIntegrity verifies one manifest entry
// against the actual artifact contents.
//
// Successful verification does not retain an open file.
func verifyArtifactIntegrity(
	root *os.Root,
	entry manifestEntry,
) (verifiedArtifact, error) {
	return verifyArtifactIntegrityWith(
		root,
		entry,
		calculateArtifactDigest,
		(*os.File).Close,
	)
}

// verifyArtifactIntegrityWith supplies explicit digest
// and close operations for integrity qualification.
//
// Failed verification returns no partial artifact.
// Cleanup failure does not replace a primary failure.
func verifyArtifactIntegrityWith(
	root *os.Root,
	entry manifestEntry,
	calculateDigest artifactDigestCalculator,
	closeFile artifactFileCloser,
) (verifiedArtifact, error) {
	if calculateDigest == nil {
		return verifiedArtifact{}, errArtifactReadFailure
	}

	var digest [sha256.Size]byte

	observed, err := observeArtifactFileWithValidation(
		root,
		entry.filename,
		nil,
		func(file *os.File) error {
			calculated, err := calculateDigest(file)
			if err != nil {
				return errArtifactReadFailure
			}

			digest = calculated

			return nil
		},
		func() error {
			if digest != entry.digest {
				return errArtifactChecksumMismatch
			}

			return nil
		},
		closeFile,
	)
	if err != nil {
		return verifiedArtifact{}, err
	}

	return verifiedArtifact{
		filename: entry.filename,
		digest:   digest,
		info:     observed,
	}, nil
}
