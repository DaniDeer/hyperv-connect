package artifact

import (
	"errors"
	"os"
	"testing"
)

func TestAcceptanceAuditBoundaryMissingArtifactDigest(t *testing.T) {
	directory := t.TempDir()
	entry := knownABCArtifactEntry()

	writeArtifactFileFixture(
		t, directory, entry.filename, "abc",
	)

	root := artifactFileRootFixture(t, directory)

	closes := 0

	result, err := verifyArtifactIntegrityWith(
		root,
		entry,
		nil,
		func(file *os.File) error {
			closes++

			return file.Close()
		},
	)

	if !errors.Is(err, errArtifactReadFailure) ||
		result != (verifiedArtifact{}) ||
		closes != 0 {
		t.Fatalf(
			"missing digest dependency: result=%+v closes=%d err=%v",
			result, closes, err,
		)
	}

	if _, err := root.Stat(entry.filename); err != nil {
		t.Fatalf("borrowed artifact root was not preserved: %v", err)
	}

	verified, err := verifyArtifactIntegrity(root, entry)

	if err != nil ||
		verified.digest != entry.digest {
		t.Fatalf("subsequent verification failed: %v", err)
	}
}
