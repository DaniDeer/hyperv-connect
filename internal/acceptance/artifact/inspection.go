package artifact

import (
	"io"
	"os"
)

// inspectVerifiedArtifact observes a previously verified
// artifact and performs an inspection using the same
// read-only file handle.
//
// The previously verified file identity and digest must
// remain consistent throughout the inspection.
func inspectVerifiedArtifact(
	root *os.Root,
	artifact verifiedArtifact,
	operation artifactReadOperation,
) error {
	if artifact.info == nil {
		return errArtifactFileChanged
	}

	if operation == nil {
		return errArtifactReadFailure
	}

	_, err := observeArtifactFile(
		root,
		artifact.filename,
		artifact.info,
		func(file *os.File) error {
			before, err := calculateArtifactDigest(file)
			if err != nil {
				return errArtifactReadFailure
			}

			if before != artifact.digest {
				return errArtifactChecksumMismatch
			}

			if _, err := file.Seek(0, io.SeekStart); err != nil {
				return errArtifactReadFailure
			}

			if err := operation(file); err != nil {
				return err
			}

			if _, err := file.Seek(0, io.SeekStart); err != nil {
				return errArtifactReadFailure
			}

			after, err := calculateArtifactDigest(file)
			if err != nil {
				return errArtifactReadFailure
			}

			if after != before {
				return errArtifactFileChanged
			}

			return nil
		},
		(*os.File).Close,
	)

	return err
}
