package artifact

import (
	"crypto/sha256"
	"errors"
	"path/filepath"
	"testing"
)

func revalidationFixture(
	t *testing.T,
) VerifiedHostArtifacts {
	t.Helper()

	_, directory, observed := inspectionArtifactFixture(t)

	return VerifiedHostArtifacts{
		directory: directory,
		artifacts: []verifiedArtifact{observed},
	}
}

func TestVerifiedHostArtifactsRevalidateValid(t *testing.T) {
	verified := revalidationFixture(t)

	if err := verified.Revalidate("artifact.exe"); err != nil {
		t.Fatalf("Revalidate() failed: %v", err)
	}

	if err := verified.Revalidate("artifact.exe"); err != nil {
		t.Fatalf("repeated Revalidate() failed: %v", err)
	}
}

func TestVerifiedHostArtifactsRevalidateUnknown(t *testing.T) {
	verified := revalidationFixture(t)

	for _, filename := range []string{
		"",
		"missing.exe",
		"ARTIFACT.EXE",
		"../artifact.exe",
		"SHA256SUMS",
	} {
		t.Run(filename, func(t *testing.T) {
			err := verified.Revalidate(filename)

			if !errors.Is(err, errUnverifiedArtifact) {
				t.Errorf(
					"Revalidate() error = %v, want %v",
					err,
					errUnverifiedArtifact,
				)
			}
		})
	}

	var zero VerifiedHostArtifacts

	if err := zero.Revalidate("artifact.exe"); !errors.Is(
		err,
		errUnverifiedArtifact,
	) {
		t.Errorf("zero-value Revalidate() error = %v", err)
	}
}

func TestVerifiedHostArtifactsRevalidateChangedContent(t *testing.T) {
	verified := revalidationFixture(t)

	writeArtifactFileFixture(
		t,
		verified.Directory(),
		"artifact.exe",
		"changed content",
	)

	err := verified.Revalidate("artifact.exe")

	if !errors.Is(err, errArtifactChecksumMismatch) {
		t.Errorf(
			"Revalidate() error = %v, want %v",
			err,
			errArtifactChecksumMismatch,
		)
	}
}

func TestVerifiedHostArtifactsRevalidateChangedIdentity(t *testing.T) {
	root, directory, observed := inspectionArtifactFixture(t)

	writeArtifactFileFixture(
		t,
		directory,
		"other.exe",
		"abc",
	)

	other, err := root.Stat("other.exe")
	if err != nil {
		t.Fatal(err)
	}

	// Preserve the expected digest but associate the
	// previous observation with a different actual file.
	observed.info = other

	verified := VerifiedHostArtifacts{
		directory: directory,
		artifacts: []verifiedArtifact{observed},
	}

	if err := verified.Revalidate("artifact.exe"); !errors.Is(
		err,
		errArtifactFileChanged,
	) {
		t.Errorf("Revalidate() error = %v, want changed identity", err)
	}
}

func TestVerifiedHostArtifactsRevalidateUnexpectedDigest(t *testing.T) {
	verified := revalidationFixture(t)

	verified.artifacts[0].digest = sha256.Sum256(
		[]byte("unexpected"),
	)

	if err := verified.Revalidate("artifact.exe"); !errors.Is(
		err,
		errArtifactChecksumMismatch,
	) {
		t.Errorf("Revalidate() error = %v, want checksum mismatch", err)
	}
}

func TestVerifiedHostArtifactsRevalidateMissingIdentity(t *testing.T) {
	verified := revalidationFixture(t)

	verified.artifacts[0].info = nil

	if err := verified.Revalidate("artifact.exe"); !errors.Is(
		err,
		errArtifactFileChanged,
	) {
		t.Errorf("Revalidate() error = %v, want missing identity", err)
	}
}

func TestVerifiedHostArtifactsRevalidateUnavailableDirectory(t *testing.T) {
	verified := revalidationFixture(t)

	verified.directory = filepath.Join(
		verified.Directory(),
		"missing",
	)

	if err := verified.Revalidate("artifact.exe"); !errors.Is(
		err,
		errArtifactDirectoryUnavailable,
	) {
		t.Errorf("Revalidate() error = %v, want unavailable directory", err)
	}
}
