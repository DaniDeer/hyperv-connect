package artifact

import "errors"

var errUnverifiedArtifact = errors.New(
	"artifact verification: artifact was not previously verified",
)

// Revalidate checks whether the named artifact still matches
// its previously verified file identity and SHA-256 digest.
//
// Revalidation does not reserve the artifact for execution.
func (v VerifiedHostArtifacts) Revalidate(filename string) (err error) {
	var expected verifiedArtifact

	for _, observed := range v.artifacts {
		if observed.filename == filename {
			expected = observed
			break
		}
	}

	if expected.filename == "" {
		return errUnverifiedArtifact
	}

	if expected.info == nil {
		return errArtifactFileChanged
	}

	root, err := openArtifactDirectory(v.directory)
	if err != nil {
		return err
	}

	defer func() {
		if closeErr := root.Close(); closeErr != nil && err == nil {
			err = errArtifactDirectoryCloseFailure
		}
	}()

	current, err := verifyArtifactIntegrity(
		root,
		manifestEntry{
			filename: expected.filename,
			digest:   expected.digest,
		},
	)
	if err != nil {
		return err
	}

	if !sameArtifactFileObservation(
		expected.info,
		current.info,
	) {
		return errArtifactFileChanged
	}

	return nil
}
