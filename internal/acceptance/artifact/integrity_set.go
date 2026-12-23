package artifact

import "os"

// verifyHostArtifactIntegrity verifies every entry of
// a validated host checksum manifest.
//
// Required artifacts must be present before individual
// artifact verification begins.
//
// Manifest order is preserved. No partial artifact set
// is returned on failure.
//
// Root ownership remains with the caller.
func verifyHostArtifactIntegrity(
	root *os.Root,
	entries []manifestEntry,
) ([]verifiedArtifact, error) {
	if err := validateRequiredHostArtifacts(entries); err != nil {
		return nil, err
	}

	if root == nil {
		return nil, errArtifactDirectoryUnavailable
	}

	verified := make([]verifiedArtifact, 0, len(entries))

	for _, entry := range entries {
		artifact, err := verifyArtifactIntegrity(root, entry)
		if err != nil {
			return nil, err
		}

		verified = append(verified, artifact)
	}

	return verified, nil
}
