package artifact

import (
	"crypto/sha256"
	"errors"
	"os"
)

var errArtifactDirectoryCloseFailure = errors.New(
	"artifact verification: artifact directory close failed",
)

// VerifiedHostArtifacts contains the successfully verified
// host artifact identities and declared build metadata.
//
// It represents completed observations rather than reserved
// or immutable filesystem resources.
type VerifiedHostArtifacts struct {
	directory string
	metadata  declaredBuildMetadata
	artifacts []verifiedArtifact
}

// Directory returns the verified artifact directory.
func (v VerifiedHostArtifacts) Directory() string {
	return v.directory
}

// SourceRevision returns the validated declared source revision.
func (v VerifiedHostArtifacts) SourceRevision() string {
	return v.metadata.sourceRevision
}

// SourceTree returns the validated declared source tree.
func (v VerifiedHostArtifacts) SourceTree() string {
	return v.metadata.sourceTree
}

// GoVersion returns the validated build toolchain version.
func (v VerifiedHostArtifacts) GoVersion() string {
	return v.metadata.goVersion
}

// ArtifactCount returns the number of verified manifest entries.
func (v VerifiedHostArtifacts) ArtifactCount() int {
	return len(v.artifacts)
}

// Digest returns the verified checksum associated with the
// exact artifact filename.
func (v VerifiedHostArtifacts) Digest(
	filename string,
) ([sha256.Size]byte, bool) {
	for _, artifact := range v.artifacts {
		if artifact.filename == filename {
			return artifact.digest, true
		}
	}

	return [sha256.Size]byte{}, false
}

type hostExecutableVerifier func(
	*os.Root,
	verifiedArtifact,
	declaredBuildMetadata,
	string,
) error

// VerifyHostArtifacts verifies the complete checksum manifest,
// declared build identity and required host executables.
//
// No partially verified result is returned on failure.
func VerifyHostArtifacts(
	directory string,
	expectedRevision string,
) (VerifiedHostArtifacts, error) {
	return verifyHostArtifactsWith(
		directory,
		expectedRevision,
		verifyExecutableArtifact,
	)
}

func verifyHostArtifactsWith(
	directory string,
	expectedRevision string,
	verifyExecutable hostExecutableVerifier,
) (result VerifiedHostArtifacts, err error) {
	if !isCompleteGitObjectID(expectedRevision) {
		return VerifiedHostArtifacts{}, errInvalidExpectedRevision
	}

	if verifyExecutable == nil {
		return VerifiedHostArtifacts{}, errInvalidEmbeddedBuildIdentity
	}

	root, err := openArtifactDirectory(directory)
	if err != nil {
		return VerifiedHostArtifacts{}, err
	}

	defer func() {
		if closeErr := root.Close(); closeErr != nil && err == nil {
			result = VerifiedHostArtifacts{}
			err = errArtifactDirectoryCloseFailure
		}
	}()

	entries, err := loadChecksumManifest(root)
	if err != nil {
		return VerifiedHostArtifacts{}, err
	}

	verified, err := verifyHostArtifactIntegrity(root, entries)
	if err != nil {
		return VerifiedHostArtifacts{}, err
	}

	var metadataArtifact verifiedArtifact

	for _, artifact := range verified {
		if artifact.filename == buildMetadataFilename {
			metadataArtifact = artifact
			break
		}
	}

	if metadataArtifact.filename == "" {
		return VerifiedHostArtifacts{}, errRequiredArtifactMissing
	}

	declared, err := verifyDeclaredBuildMetadata(
		root,
		metadataArtifact,
		expectedRevision,
	)
	if err != nil {
		return VerifiedHostArtifacts{}, err
	}

	for _, artifact := range verified {
		switch artifact.filename {
		case hostExecutableFilename,
			acceptanceExecutableFilename,
			hostRegressionFilename,
			gatewayRegressionFilename,
			dependencyRegressionFilename:

			if err := verifyExecutable(
				root,
				artifact,
				declared,
				expectedRevision,
			); err != nil {
				return VerifiedHostArtifacts{}, err
			}
		}
	}

	return VerifiedHostArtifacts{
		directory: directory,
		metadata:  declared,
		artifacts: verified,
	}, nil
}
