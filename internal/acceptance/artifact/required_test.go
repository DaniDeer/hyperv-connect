package artifact

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func requiredHostArtifactFixture() []string {
	return []string{
		"hyperv-connect-host.exe",
		"hyperv-connect-acceptance.exe",
		"hyperv-connect-host.test.exe",
		"hyperv-connect-gateway.test.exe",
		"hyperv-connect-dependencylog.test.exe",
		"build-info.txt",
	}
}

func requiredArtifactManifestFixture(
	t *testing.T,
	filenames []string,
) []manifestEntry {
	t.Helper()

	var input strings.Builder

	for _, filename := range filenames {
		input.WriteString(manifestLine(filename))
		input.WriteByte('\n')
	}

	entries, err := readChecksumManifest(
		strings.NewReader(input.String()),
	)
	if err != nil {
		t.Fatalf("invalid manifest fixture: %v", err)
	}

	return entries
}

func TestValidateRequiredHostArtifactsValid(t *testing.T) {
	reversed := requiredHostArtifactFixture()
	slices.Reverse(reversed)

	legacy := append(
		requiredHostArtifactFixture(),
		"host.ps1",
		"run-host.ps1",
		"guest.sh",
		"README.md",
	)

	extended := append(
		requiredHostArtifactFixture(),
		"host-profile.example.yaml",
		"guest-profile.example.yaml",
		"verify-profile.example.yaml",
	)

	tests := []struct {
		name      string
		filenames []string
	}{
		{
			"exact_required_artifacts",
			requiredHostArtifactFixture(),
		},
		{
			"reversed_manifest_order",
			reversed,
		},
		{
			"additional_legacy_artifacts",
			legacy,
		},
		{
			"additional_native_artifacts",
			extended,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			entries := requiredArtifactManifestFixture(
				t, test.filenames,
			)

			original := slices.Clone(entries)

			if err := validateRequiredHostArtifacts(entries); err != nil {
				t.Fatalf("validateRequiredHostArtifacts() failed: %v", err)
			}

			if !slices.Equal(entries, original) {
				t.Error("validateRequiredHostArtifacts() modified the manifest")
			}
		})
	}
}

func TestValidateRequiredHostArtifactsMissing(t *testing.T) {
	for index, missing := range requiredHostArtifactFixture() {
		t.Run(missing, func(t *testing.T) {
			filenames := requiredHostArtifactFixture()

			filenames = slices.Delete(filenames, index, index+1)

			entries := requiredArtifactManifestFixture(t, filenames)

			assertRequiredArtifactFailure(
				t,
				validateRequiredHostArtifacts(entries),
			)
		})
	}
}

func TestValidateRequiredHostArtifactsNoncanonical(t *testing.T) {
	uppercaseHost := requiredHostArtifactFixture()
	uppercaseHost[0] = "HYPERV-CONNECT-HOST.EXE"

	uppercaseMetadata := requiredHostArtifactFixture()
	uppercaseMetadata[5] = "BUILD-INFO.TXT"

	wrongExtension := requiredHostArtifactFixture()
	wrongExtension[2] = "hyperv-connect-host.exe.test"

	suffixedHost := requiredHostArtifactFixture()
	suffixedHost[0] = "hyperv-connect-host.exe.backup"

	tests := []struct {
		name      string
		filenames []string
	}{
		{
			"uppercase_host_filename",
			uppercaseHost,
		},
		{
			"uppercase_metadata_filename",
			uppercaseMetadata,
		},
		{
			"incorrect_test_extension",
			wrongExtension,
		},
		{
			"additional_host_suffix",
			suffixedHost,
		},
		{
			"legacy_manifest_without_native_cli",
			[]string{
				"hyperv-connect-host.exe",
				"hyperv-connect-host.test.exe",
				"hyperv-connect-gateway.test.exe",
				"hyperv-connect-dependencylog.test.exe",
				"build-info.txt",
				"run-host.ps1",
			},
		},
		{
			"unrelated_artifacts",
			[]string{
				"README.md",
				"guest.sh",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			entries := requiredArtifactManifestFixture(
				t, test.filenames,
			)

			assertRequiredArtifactFailure(
				t,
				validateRequiredHostArtifacts(entries),
			)
		})
	}
}

func TestValidateRequiredHostArtifactsEmpty(t *testing.T) {
	tests := []struct {
		name    string
		entries []manifestEntry
	}{
		{"nil_manifest", nil},
		{"empty_manifest", []manifestEntry{}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assertRequiredArtifactFailure(
				t,
				validateRequiredHostArtifacts(test.entries),
			)
		})
	}
}

func assertRequiredArtifactFailure(t *testing.T, err error) {
	t.Helper()

	if !errors.Is(err, errRequiredArtifactMissing) {
		t.Fatalf("validateRequiredHostArtifacts() returned an unexpected error: %v", err)
	}

	if err.Error() != errRequiredArtifactMissing.Error() {
		t.Error("validateRequiredHostArtifacts() returned noncanonical diagnostics")
	}
}
