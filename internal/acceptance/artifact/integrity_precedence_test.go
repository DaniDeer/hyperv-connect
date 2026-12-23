package artifact

import (
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"testing"
)

func TestVerifyArtifactIntegrityErrorPrecedence(t *testing.T) {
	tests := []struct {
		name          string
		changeContent bool
		failCleanup   bool
		want          error
	}{
		{
			name:        "checksum mismatch precedes cleanup failure",
			failCleanup: true,
			want:        errArtifactChecksumMismatch,
		},
		{
			name:          "observed change precedes checksum mismatch",
			changeContent: true,
			want:          errArtifactFileChanged,
		},
		{
			name:          "observed change precedes mismatch and cleanup failure",
			changeContent: true,
			failCleanup:   true,
			want:          errArtifactFileChanged,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()

			const filename = "artifact.bin"

			writeArtifactFileFixture(
				t,
				directory,
				filename,
				"unexpected",
			)

			root := artifactFileRootFixture(t, directory)

			entry := manifestEntry{
				filename: filename,
				digest:   sha256.Sum256([]byte("expected")),
			}

			closeCalls := 0

			verified, err := verifyArtifactIntegrityWith(
				root,
				entry,
				func(reader io.Reader) ([sha256.Size]byte, error) {
					digest, err := calculateArtifactDigest(reader)
					if err != nil {
						return [sha256.Size]byte{}, err
					}

					if test.changeContent {
						writeArtifactFileFixture(
							t,
							directory,
							filename,
							"changed after digest calculation",
						)
					}

					return digest, nil
				},
				func(file *os.File) error {
					closeCalls++

					if err := file.Close(); err != nil {
						return err
					}

					if test.failCleanup {
						return errors.New("synthetic cleanup failure")
					}

					return nil
				},
			)

			if !errors.Is(err, test.want) {
				t.Errorf(
					"verifyArtifactIntegrityWith() error = %v, want %v",
					err,
					test.want,
				)
			}

			if verified.filename != "" ||
				verified.digest != ([sha256.Size]byte{}) ||
				verified.info != nil {
				t.Error("failed integrity verification returned partial artifact")
			}

			if closeCalls != 1 {
				t.Errorf("cleanup calls = %d, want 1", closeCalls)
			}
		})
	}
}
