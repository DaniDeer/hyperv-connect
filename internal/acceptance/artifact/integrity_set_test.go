package artifact

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func hostIntegrityManifestFixture(
	t *testing.T,
	filenames []string,
) []manifestEntry {
	t.Helper()

	const digest = "ba7816bf8f01cfea414140de5dae2223" +
		"b00361a396177a9cb410ff61f20015ad"

	var input strings.Builder

	for _, filename := range filenames {
		input.WriteString(digest + "  " + filename + "\n")
	}

	entries, err := readChecksumManifest(
		strings.NewReader(input.String()),
	)
	if err != nil {
		t.Fatalf("invalid host integrity manifest fixture: %v", err)
	}

	return entries
}

func TestVerifyHostArtifactIntegrityValid(t *testing.T) {
	reversed := requiredHostArtifactFixture()
	slices.Reverse(reversed)

	extended := append(
		requiredHostArtifactFixture(),
		"host.ps1",
		"README.md",
		"additional-artifact.txt",
	)

	tests := []struct {
		name      string
		filenames []string
	}{
		{
			"required_artifacts",
			requiredHostArtifactFixture(),
		},
		{
			"reversed_manifest_order",
			reversed,
		},
		{
			"additional_manifest_artifacts",
			extended,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()

			for _, filename := range test.filenames {
				writeArtifactFileFixture(
					t, directory, filename, "abc",
				)
			}

			root := artifactFileRootFixture(t, directory)

			entries := hostIntegrityManifestFixture(
				t, test.filenames,
			)

			original := slices.Clone(entries)

			got, err := verifyHostArtifactIntegrity(root, entries)
			if err != nil {
				t.Fatalf("verifyHostArtifactIntegrity() failed: %v", err)
			}

			if len(got) != len(test.filenames) {
				t.Fatalf(
					"verified artifacts = %d, want %d",
					len(got),
					len(test.filenames),
				)
			}

			for i, artifact := range got {
				if artifact.filename != test.filenames[i] {
					t.Errorf("incorrect artifact filename or order at index %d", i)
				}

				if artifact.digest != knownABCArtifactEntry().digest {
					t.Errorf("incorrect verified digest at index %d", i)
				}

				if artifact.info == nil {
					t.Fatalf("missing file identity at index %d", i)
				}

				expected, err := os.Stat(
					filepath.Join(directory, test.filenames[i]),
				)
				if err != nil {
					t.Fatal(err)
				}

				if !os.SameFile(artifact.info, expected) {
					t.Errorf("incorrect artifact identity at index %d", i)
				}
			}

			if !slices.Equal(entries, original) {
				t.Error("artifact verification modified the supplied manifest")
			}

			if _, err := root.Stat("."); err != nil {
				t.Errorf("artifact root was not preserved: %v", err)
			}
		})
	}
}

func TestVerifyHostArtifactIntegrityMissingRequirements(t *testing.T) {
	directory := t.TempDir()

	root := artifactFileRootFixture(t, directory)

	filenames := requiredHostArtifactFixture()
	filenames = slices.Delete(filenames, 1, 2)

	entries := hostIntegrityManifestFixture(t, filenames)

	got, err := verifyHostArtifactIntegrity(root, entries)

	assertHostArtifactSetFailure(
		t, got, err, errRequiredArtifactMissing,
	)
}

func TestVerifyHostArtifactIntegrityInvalid(t *testing.T) {
	tests := []struct {
		name     string
		target   string
		invalid  string
		addExtra bool
		want     error
	}{
		{
			"first_required_artifact_missing",
			"hyperv-connect-host.exe",
			"missing",
			false,
			errArtifactFileUnavailable,
		},
		{
			"last_required_artifact_missing",
			"build-info.txt",
			"missing",
			false,
			errArtifactFileUnavailable,
		},
		{
			"required_artifact_checksum_mismatch",
			"hyperv-connect-gateway.test.exe",
			"checksum",
			false,
			errArtifactChecksumMismatch,
		},
		{
			"required_artifact_is_directory",
			"hyperv-connect-host.exe",
			"directory",
			false,
			errInvalidArtifactFileType,
		},
		{
			"additional_artifact_missing",
			"additional.txt",
			"missing",
			true,
			errArtifactFileUnavailable,
		},
		{
			"additional_artifact_checksum_mismatch",
			"additional.txt",
			"checksum",
			true,
			errArtifactChecksumMismatch,
		},
		{
			"additional_artifact_is_directory",
			"additional.txt",
			"directory",
			true,
			errInvalidArtifactFileType,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()

			filenames := requiredHostArtifactFixture()

			if test.addExtra {
				filenames = append(filenames, "additional.txt")
			}

			for _, filename := range filenames {
				if filename != test.target {
					writeArtifactFileFixture(
						t, directory, filename, "abc",
					)

					continue
				}

				switch test.invalid {
				case "missing":
					continue

				case "checksum":
					writeArtifactFileFixture(
						t, directory, filename, "abd",
					)

				case "directory":
					if err := os.Mkdir(
						filepath.Join(directory, filename),
						0o700,
					); err != nil {
						t.Fatal(err)
					}
				}
			}

			root := artifactFileRootFixture(t, directory)

			entries := hostIntegrityManifestFixture(t, filenames)

			got, err := verifyHostArtifactIntegrity(root, entries)

			assertHostArtifactSetFailure(
				t, got, err, test.want,
			)

			if _, err := root.Stat("."); err != nil {
				t.Errorf("artifact root was not preserved: %v", err)
			}
		})
	}
}

func TestVerifyHostArtifactIntegrityUnavailableRoot(t *testing.T) {
	entries := hostIntegrityManifestFixture(
		t, requiredHostArtifactFixture(),
	)

	got, err := verifyHostArtifactIntegrity(nil, entries)

	assertHostArtifactSetFailure(
		t, got, err, errArtifactDirectoryUnavailable,
	)
}

func assertHostArtifactSetFailure(
	t *testing.T,
	got []verifiedArtifact,
	err error,
	want error,
) {
	t.Helper()

	if !errors.Is(err, want) {
		t.Fatalf("host artifact integrity error = %v, want %v", err, want)
	}

	if err.Error() != want.Error() {
		t.Error("host artifact integrity verification returned noncanonical diagnostics")
	}

	if got != nil {
		t.Error("host artifact integrity returned a partial artifact set")
	}
}
