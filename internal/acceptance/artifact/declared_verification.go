package artifact

import (
	"errors"
	"os"
)

var errUnexpectedBuildMetadataArtifact = errors.New(
	"artifact verification: unexpected build metadata artifact",
)

// verifyDeclaredBuildMetadata verifies the declared build
// identity of the previously verified build metadata artifact.
//
// No partially validated metadata is returned on failure.
func verifyDeclaredBuildMetadata(
	root *os.Root,
	artifact verifiedArtifact,
	expectedRevision string,
) (declaredBuildMetadata, error) {
	if artifact.filename != buildMetadataFilename {
		return declaredBuildMetadata{}, errUnexpectedBuildMetadataArtifact
	}

	var metadata declaredBuildMetadata

	err := inspectVerifiedArtifact(
		root,
		artifact,
		func(file *os.File) error {
			parsed, err := readBuildMetadata(file)
			if err != nil {
				return err
			}

			if err := validateDeclaredBuildIdentity(
				parsed,
				expectedRevision,
			); err != nil {
				return err
			}

			metadata = parsed

			return nil
		},
	)
	if err != nil {
		return declaredBuildMetadata{}, err
	}

	return metadata, nil
}
