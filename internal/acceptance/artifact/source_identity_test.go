package artifact

import (
	"errors"
	"strings"
	"testing"
)

const expectedSourceRevisionFixture = "d71cdb8aa755ea1ff62c0084a77db399c0c1da0a"

func declaredBuildIdentityFixture(t *testing.T) declaredBuildMetadata {
	t.Helper()

	metadata, err := readBuildMetadata(
		strings.NewReader(declaredBuildHeaderFixture),
	)
	if err != nil {
		t.Fatalf("invalid build identity fixture: %v", err)
	}

	return metadata
}

func TestValidateDeclaredBuildIdentityValid(t *testing.T) {
	tests := []struct {
		name             string
		expectedRevision string
		uppercase        bool
		goVersion        string
	}{
		{
			"matching_source_revision",
			expectedSourceRevisionFixture,
			false,
			"go1.26.12",
		},
		{
			"uppercase_expected_revision",
			strings.ToUpper(expectedSourceRevisionFixture),
			false,
			"go1.26.12",
		},
		{
			"uppercase_declared_git_identities",
			expectedSourceRevisionFixture,
			true,
			"go1.26.12",
		},
		{
			"alternative_valid_toolchain_version",
			expectedSourceRevisionFixture,
			false,
			"go1.26.13",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			metadata := declaredBuildIdentityFixture(t)

			if test.uppercase {
				metadata.sourceRevision = strings.ToUpper(
					metadata.sourceRevision,
				)

				metadata.sourceTree = strings.ToUpper(
					metadata.sourceTree,
				)
			}

			metadata.goVersion = test.goVersion

			err := validateDeclaredBuildIdentity(
				metadata,
				test.expectedRevision,
			)

			if err != nil {
				t.Fatalf("validateDeclaredBuildIdentity() failed: %v", err)
			}
		})
	}
}

func TestValidateDeclaredBuildIdentityInvalid(t *testing.T) {
	tests := []struct {
		name  string
		field string
		value string
		want  error
	}{
		{"missing_expected_revision", "expected", "", errInvalidExpectedRevision},
		{"short_expected_revision", "expected", "d71cdb8", errInvalidExpectedRevision},
		{"long_expected_revision", "expected", strings.Repeat("a", 41), errInvalidExpectedRevision},
		{"nonhex_expected_revision", "expected", strings.Repeat("g", 40), errInvalidExpectedRevision},
		{"missing_declared_revision", "revision", "", errInvalidDeclaredRevision},
		{"short_declared_revision", "revision", "d71cdb8", errInvalidDeclaredRevision},
		{"long_declared_revision", "revision", strings.Repeat("a", 41), errInvalidDeclaredRevision},
		{"nonhex_declared_revision", "revision", strings.Repeat("z", 40), errInvalidDeclaredRevision},
		{"different_expected_revision", "expected", strings.Repeat("a", 40), errUnexpectedSourceRevision},
		{"different_declared_revision", "revision", strings.Repeat("b", 40), errUnexpectedSourceRevision},
		{"missing_source_tree", "tree", "", errInvalidSourceTree},
		{"short_source_tree", "tree", strings.Repeat("a", 39), errInvalidSourceTree},
		{"long_source_tree", "tree", strings.Repeat("a", 41), errInvalidSourceTree},
		{"nonhex_source_tree", "tree", strings.Repeat("x", 40), errInvalidSourceTree},
		{"missing_source_state", "state", "", errUncleanBuildSource},
		{"dirty_source", "state", "dirty", errUncleanBuildSource},
		{"unknown_source_state", "state", "unknown", errUncleanBuildSource},
		{"uppercase_source_state", "state", "CLEAN", errUncleanBuildSource},
		{"missing_build_target", "target", "", errUnexpectedBuildTarget},
		{"linux_build_target", "target", "linux/amd64", errUnexpectedBuildTarget},
		{"windows_arm64_target", "target", "windows/arm64", errUnexpectedBuildTarget},
		{"windows_386_target", "target", "windows/386", errUnexpectedBuildTarget},
		{"uppercase_build_target", "target", "Windows/AMD64", errUnexpectedBuildTarget},
		{"missing_cgo_setting", "cgo", "", errUnexpectedCGOSetting},
		{"enabled_cgo", "cgo", "1", errUnexpectedCGOSetting},
		{"boolean_cgo_setting", "cgo", "false", errUnexpectedCGOSetting},
		{"missing_go_version", "version", "", errInvalidBuildGoVersion},
		{"missing_go_prefix", "version", "1.26.12", errInvalidBuildGoVersion},
		{"invalid_go_version", "version", "go1.26.invalid", errInvalidBuildGoVersion},
		{"unversioned_go", "version", "go", errInvalidBuildGoVersion},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			metadata := declaredBuildIdentityFixture(t)

			expected := expectedSourceRevisionFixture

			switch test.field {
			case "expected":
				expected = test.value

			case "revision":
				metadata.sourceRevision = test.value

			case "tree":
				metadata.sourceTree = test.value

			case "state":
				metadata.sourceState = test.value

			case "target":
				metadata.target = test.value

			case "cgo":
				metadata.cgoEnabled = test.value

			case "version":
				metadata.goVersion = test.value

			default:
				t.Fatal("invalid build identity fixture field")
			}

			err := validateDeclaredBuildIdentity(
				metadata,
				expected,
			)

			if !errors.Is(err, test.want) {
				t.Fatalf(
					"validateDeclaredBuildIdentity() error = %v, want %v",
					err,
					test.want,
				)
			}

			if err.Error() != test.want.Error() {
				t.Error("validateDeclaredBuildIdentity() returned noncanonical diagnostics")
			}
		})
	}
}
