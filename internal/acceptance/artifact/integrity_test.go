package artifact

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func knownABCArtifactEntry() manifestEntry {
	return manifestEntry{
		filename: "artifact.exe",
		digest: [32]byte{
			0xba, 0x78, 0x16, 0xbf, 0x8f, 0x01, 0xcf, 0xea,
			0x41, 0x41, 0x40, 0xde, 0x5d, 0xae, 0x22, 0x23,
			0xb0, 0x03, 0x61, 0xa3, 0x96, 0x17, 0x7a, 0x9c,
			0xb4, 0x10, 0xff, 0x61, 0xf2, 0x00, 0x15, 0xad,
		},
	}
}

func TestVerifyArtifactIntegrityValid(t *testing.T) {
	directory := t.TempDir()

	entry := knownABCArtifactEntry()

	path := writeArtifactFileFixture(
		t, directory, entry.filename, "abc",
	)

	root := artifactFileRootFixture(t, directory)

	got, err := verifyArtifactIntegrity(root, entry)
	if err != nil {
		t.Fatalf("verifyArtifactIntegrity() failed: %v", err)
	}

	if got.filename != entry.filename {
		t.Error("verified artifact has an unexpected filename")
	}

	if got.digest != entry.digest {
		t.Error("verified artifact has an unexpected digest")
	}

	if got.info == nil {
		t.Fatal("verified artifact has no file identity")
	}

	expected, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if !os.SameFile(got.info, expected) {
		t.Error("verified artifact has an unexpected file identity")
	}

	if _, err := root.Stat("."); err != nil {
		t.Errorf("artifact root was not preserved: %v", err)
	}
}

func TestVerifyArtifactIntegrityEmpty(t *testing.T) {
	directory := t.TempDir()

	entry := manifestEntry{
		filename: "empty.exe",
		digest: [32]byte{
			0xe3, 0xb0, 0xc4, 0x42, 0x98, 0xfc, 0x1c, 0x14,
			0x9a, 0xfb, 0xf4, 0xc8, 0x99, 0x6f, 0xb9, 0x24,
			0x27, 0xae, 0x41, 0xe4, 0x64, 0x9b, 0x93, 0x4c,
			0xa4, 0x95, 0x99, 0x1b, 0x78, 0x52, 0xb8, 0x55,
		},
	}

	writeArtifactFileFixture(
		t, directory, entry.filename, "",
	)

	root := artifactFileRootFixture(t, directory)

	got, err := verifyArtifactIntegrity(root, entry)
	if err != nil {
		t.Fatalf("verifyArtifactIntegrity() failed: %v", err)
	}

	if got.filename != entry.filename || got.digest != entry.digest {
		t.Error("incorrect empty artifact verification result")
	}

	if got.info == nil || got.info.Size() != 0 {
		t.Error("incorrect empty artifact file identity")
	}
}

func TestVerifyArtifactIntegrityInvalid(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		create   string
		want     error
	}{
		{
			"checksum_mismatch",
			"artifact.exe",
			"wrong_content",
			errArtifactChecksumMismatch,
		},
		{
			"missing_artifact",
			"artifact.exe",
			"none",
			errArtifactFileUnavailable,
		},
		{
			"invalid_filename",
			"../artifact.exe",
			"none",
			errInvalidArtifactFilename,
		},
		{
			"directory_artifact",
			"artifact.exe",
			"directory",
			errInvalidArtifactFileType,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()

			entry := knownABCArtifactEntry()
			entry.filename = test.filename

			switch test.create {
			case "wrong_content":
				writeArtifactFileFixture(
					t, directory, entry.filename, "abd",
				)

			case "directory":
				if err := os.Mkdir(
					filepath.Join(directory, entry.filename),
					0o700,
				); err != nil {
					t.Fatal(err)
				}
			}

			root := artifactFileRootFixture(t, directory)

			got, err := verifyArtifactIntegrity(root, entry)

			assertArtifactIntegrityFailure(
				t, got, err, test.want,
			)
		})
	}
}

func TestVerifyArtifactIntegrityLifecycle(t *testing.T) {
	tests := []struct {
		name          string
		digestFailure bool
		mismatch      bool
		closeFailure  bool
		want          error
	}{
		{
			name: "successful_verification",
		},
		{
			name:          "digest_read_failure",
			digestFailure: true,
			want:          errArtifactReadFailure,
		},
		{
			name:     "checksum_mismatch",
			mismatch: true,
			want:     errArtifactChecksumMismatch,
		},
		{
			name:         "close_failure",
			closeFailure: true,
			want:         errArtifactCloseFailure,
		},
		{
			name:          "read_and_close_failure",
			digestFailure: true,
			closeFailure:  true,
			want:          errArtifactReadFailure,
		},
		{
			name:         "mismatch_and_close_failure",
			mismatch:     true,
			closeFailure: true,
			want:         errArtifactChecksumMismatch,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()

			entry := knownABCArtifactEntry()

			content := "abc"

			if test.mismatch {
				content = "abd"
			}

			writeArtifactFileFixture(
				t, directory, entry.filename, content,
			)

			root := artifactFileRootFixture(t, directory)

			var acquired *os.File

			digestCalls := 0
			closeCalls := 0

			got, err := verifyArtifactIntegrityWith(
				root,
				entry,
				func(reader io.Reader) ([32]byte, error) {
					digestCalls++

					var ok bool

					acquired, ok = reader.(*os.File)
					if !ok {
						t.Fatal("digest reader is not the acquired artifact file")
					}

					if test.digestFailure {
						return [32]byte{}, errors.New(
							"sensitive underlying read diagnostics",
						)
					}

					return calculateArtifactDigest(reader)
				},
				func(file *os.File) error {
					closeCalls++

					if file != acquired {
						t.Error("cleanup received an unexpected file handle")
					}

					if err := file.Close(); err != nil {
						return err
					}

					if test.closeFailure {
						return errors.New("sensitive underlying close diagnostics")
					}

					return nil
				},
			)

			if test.want != nil {
				assertArtifactIntegrityFailure(
					t, got, err, test.want,
				)
			} else if err != nil {
				t.Fatalf("verifyArtifactIntegrityWith() failed: %v", err)
			}

			if digestCalls != 1 || closeCalls != 1 {
				t.Errorf(
					"digest calls = %d, close calls = %d; want 1 each",
					digestCalls,
					closeCalls,
				)
			}

			assertAcquisitionHandleClosed(t, acquired)

			if _, err := root.Stat("."); err != nil {
				t.Errorf("artifact root was not preserved: %v", err)
			}
		})
	}
}

func TestVerifyArtifactIntegrityChangedDuringDigest(t *testing.T) {
	directory := t.TempDir()

	entry := knownABCArtifactEntry()

	writeArtifactFileFixture(
		t, directory, entry.filename, "abc",
	)

	root := artifactFileRootFixture(t, directory)

	var acquired *os.File

	got, err := verifyArtifactIntegrityWith(
		root,
		entry,
		func(reader io.Reader) ([32]byte, error) {
			var ok bool

			acquired, ok = reader.(*os.File)
			if !ok {
				t.Fatal("digest reader is not the acquired artifact file")
			}

			digest, err := calculateArtifactDigest(reader)
			if err != nil {
				return [32]byte{}, err
			}

			writeArtifactFileFixture(
				t, directory, entry.filename,
				"modified after digest calculation",
			)

			return digest, nil
		},
		(*os.File).Close,
	)

	assertArtifactIntegrityFailure(
		t, got, err, errArtifactFileChanged,
	)

	assertAcquisitionHandleClosed(t, acquired)
}

func assertArtifactIntegrityFailure(
	t *testing.T,
	got verifiedArtifact,
	err error,
	want error,
) {
	t.Helper()

	if !errors.Is(err, want) {
		t.Fatalf("artifact integrity error = %v, want %v", err, want)
	}

	if err.Error() != want.Error() {
		t.Error("artifact integrity verification returned noncanonical diagnostics")
	}

	if got.filename != "" ||
		got.digest != ([32]byte{}) ||
		got.info != nil {
		t.Error("artifact integrity verification returned a partial artifact")
	}
}
