package artifact

import (
	"io"
	"os"
	"runtime/debug"
)

type embeddedMetadataReader func(io.ReaderAt) (*debug.BuildInfo, error)

// verifyExecutableArtifact verifies the executable format,
// embedded build identity and expected executable role of a
// previously verified artifact.
func verifyExecutableArtifact(
	root *os.Root,
	artifact verifiedArtifact,
	declared declaredBuildMetadata,
	expectedRevision string,
) error {
	return verifyExecutableArtifactWith(
		root,
		artifact,
		declared,
		expectedRevision,
		readEmbeddedBuildMetadata,
	)
}

// verifyExecutableArtifactWith composes executable verification
// using the supplied embedded build metadata reader.
func verifyExecutableArtifactWith(
	root *os.Root,
	artifact verifiedArtifact,
	declared declaredBuildMetadata,
	expectedRevision string,
	readMetadata embeddedMetadataReader,
) error {
	if _, err := expectedExecutablePackage(artifact.filename); err != nil {
		return err
	}

	if readMetadata == nil {
		return errEmbeddedBuildMetadataUnavailable
	}

	return inspectVerifiedArtifact(
		root,
		artifact,
		func(file *os.File) error {
			if err := validateWindowsExecutable(file); err != nil {
				return err
			}

			metadata, err := readMetadata(file)
			if err != nil {
				return err
			}

			if err := validateExecutableBuildIdentity(
				metadata,
				declared,
				expectedRevision,
			); err != nil {
				return err
			}

			return validateExecutableRole(
				artifact.filename,
				metadata,
			)
		},
	)
}
