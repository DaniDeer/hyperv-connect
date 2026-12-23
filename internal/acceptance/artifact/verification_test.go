package artifact

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"strings"
	"testing"
)

const completeVerificationExtraFixture = "additional acceptance artifact\n"

func completeVerificationDirectoryFixture(
	t *testing.T,
	omit string,
	replacements map[string]string,
) string {
	t.Helper()

	directory := t.TempDir()

	filenames := []string{
		"hyperv-connect-gateway.test.exe",
		"README.txt",
		"build-info.txt",
		"hyperv-connect-host.exe",
		"hyperv-connect-acceptance.exe",
		"hyperv-connect-dependencylog.test.exe",
		"hyperv-connect-host.test.exe",
	}

	var manifest strings.Builder

	for _, filename := range filenames {
		if filename == omit {
			continue
		}

		content := executableVerificationPEFixture()

		switch filename {
		case "build-info.txt":
			content = declaredVerificationContentFixture
		case "README.txt":
			content = completeVerificationExtraFixture
		}

		if replacement, ok := replacements[filename]; ok {
			content = replacement
		}

		writeArtifactFileFixture(
			t,
			directory,
			filename,
			content,
		)

		fmt.Fprintf(
			&manifest,
			"%x  %s\n",
			sha256.Sum256([]byte(content)),
			filename,
		)
	}

	writeArtifactFileFixture(
		t,
		directory,
		"SHA256SUMS",
		manifest.String(),
	)

	return directory
}

// completeVerificationExecutableFixture provides independent
// synthetic embedded metadata while exercising the actual
// executable verification composition.
func completeVerificationExecutableFixture(
	root *os.Root,
	artifact verifiedArtifact,
	declared declaredBuildMetadata,
	expectedRevision string,
) error {
	paths := map[string]string{
		"hyperv-connect-host.exe":               "github.com/DaniDeer/hyperv-connect/cmd/host",
		"hyperv-connect-host.test.exe":          "github.com/DaniDeer/hyperv-connect/cmd/host",
		"hyperv-connect-acceptance.exe":         "github.com/DaniDeer/hyperv-connect/cmd/acceptance",
		"hyperv-connect-gateway.test.exe":       "github.com/DaniDeer/hyperv-connect/internal/gateway.test",
		"hyperv-connect-dependencylog.test.exe": "github.com/DaniDeer/hyperv-connect/internal/dependencylog.test",
	}

	metadata := &debug.BuildInfo{
		GoVersion: "go1.26.12",
		Path:      paths[artifact.filename],
		Main: debug.Module{
			Path: "github.com/DaniDeer/hyperv-connect",
		},
		Settings: []debug.BuildSetting{
			{Key: "-buildmode", Value: "exe"},
			{Key: "-trimpath", Value: "true"},
			{Key: "GOOS", Value: "windows"},
			{Key: "GOARCH", Value: "amd64"},
			{Key: "CGO_ENABLED", Value: "0"},
			{Key: "vcs", Value: "git"},
			{Key: "vcs.revision", Value: declaredVerificationRevisionFixture},
			{Key: "vcs.modified", Value: "false"},
		},
	}

	return verifyExecutableArtifactWith(
		root,
		artifact,
		declared,
		expectedRevision,
		func(_ io.ReaderAt) (*debug.BuildInfo, error) {
			return metadata, nil
		},
	)
}

func TestVerifyHostArtifactsValid(t *testing.T) {
	directory := completeVerificationDirectoryFixture(
		t,
		"",
		nil,
	)

	var acquired *os.Root
	calls := make(map[string]int)

	result, err := verifyHostArtifactsWith(
		directory,
		declaredVerificationRevisionFixture,
		func(
			root *os.Root,
			artifact verifiedArtifact,
			declared declaredBuildMetadata,
			revision string,
		) error {
			acquired = root
			calls[artifact.filename]++

			return completeVerificationExecutableFixture(
				root,
				artifact,
				declared,
				revision,
			)
		},
	)
	if err != nil {
		t.Fatalf("verifyHostArtifactsWith() failed: %v", err)
	}

	if result.Directory() != directory {
		t.Errorf("unexpected artifact directory")
	}

	if result.SourceRevision() != declaredVerificationRevisionFixture {
		t.Errorf("unexpected source revision")
	}

	if result.SourceTree() != "de7bd80cd2958a7e9916e804e8241ce059217625" {
		t.Errorf("unexpected source tree")
	}

	if result.GoVersion() != "go1.26.12" {
		t.Errorf("unexpected Go version")
	}

	if result.ArtifactCount() != 7 {
		t.Errorf(
			"artifact count = %d, want 7",
			result.ArtifactCount(),
		)
	}

	expectedExecutables := []string{
		"hyperv-connect-host.exe",
		"hyperv-connect-acceptance.exe",
		"hyperv-connect-host.test.exe",
		"hyperv-connect-gateway.test.exe",
		"hyperv-connect-dependencylog.test.exe",
	}

	if len(calls) != len(expectedExecutables) {
		t.Errorf("unexpected executable verification count")
	}

	expectedDigest := sha256.Sum256(
		[]byte(executableVerificationPEFixture()),
	)

	for _, filename := range expectedExecutables {
		if calls[filename] != 1 {
			t.Errorf(
				"verification calls for %s = %d, want 1",
				filename,
				calls[filename],
			)
		}

		digest, ok := result.Digest(filename)
		if !ok || digest != expectedDigest {
			t.Errorf("unexpected digest for %s", filename)
		}
	}

	extraDigest, ok := result.Digest("README.txt")
	if !ok || extraDigest != sha256.Sum256([]byte(completeVerificationExtraFixture)) {
		t.Errorf("unexpected additional artifact digest")
	}

	metadataDigest, ok := result.Digest("build-info.txt")
	if !ok || metadataDigest != sha256.Sum256([]byte(declaredVerificationContentFixture)) {
		t.Errorf("unexpected build metadata digest")
	}

	for _, filename := range []string{
		"unknown.exe",
		"HYPERV-CONNECT-HOST.EXE",
		"SHA256SUMS",
	} {
		digest, ok := result.Digest(filename)

		if ok || digest != ([sha256.Size]byte{}) {
			t.Errorf("unexpected digest for %s", filename)
		}
	}

	if acquired == nil {
		t.Fatal("artifact directory handle unavailable")
	}

	if _, err := acquired.Stat("."); err == nil {
		t.Errorf("artifact directory handle was not released")
	}
}

func TestVerifyHostArtifactsInvalid(t *testing.T) {
	tests := []struct {
		name         string
		omit         string
		replacements map[string]string
		revision     string
		tamper       bool
		want         error
	}{
		{
			name: "missing required executable",
			omit: "hyperv-connect-acceptance.exe",
			want: errRequiredArtifactMissing,
		},
		{
			name: "missing build metadata",
			omit: "build-info.txt",
			want: errRequiredArtifactMissing,
		},
		{
			name:   "additional artifact checksum mismatch",
			tamper: true,
			want:   errArtifactChecksumMismatch,
		},
		{
			name: "invalid declared build metadata",
			replacements: map[string]string{
				"build-info.txt": "invalid build metadata\n",
			},
			want: errInvalidBuildMetadata,
		},
		{
			name:     "unexpected source revision",
			revision: strings.Repeat("a", 40),
			want:     errUnexpectedSourceRevision,
		},
		{
			name:     "invalid expected source revision",
			revision: "invalid",
			want:     errInvalidExpectedRevision,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := completeVerificationDirectoryFixture(
				t,
				test.omit,
				test.replacements,
			)

			if test.tamper {
				writeArtifactFileFixture(
					t,
					directory,
					"README.txt",
					"changed additional artifact",
				)
			}

			revision := test.revision
			if revision == "" {
				revision = declaredVerificationRevisionFixture
			}

			calls := 0

			result, err := verifyHostArtifactsWith(
				directory,
				revision,
				func(
					_ *os.Root,
					_ verifiedArtifact,
					_ declaredBuildMetadata,
					_ string,
				) error {
					calls++
					return nil
				},
			)

			if !errors.Is(err, test.want) {
				t.Errorf(
					"verifyHostArtifactsWith() error = %v, want %v",
					err,
					test.want,
				)
			}

			if !reflect.DeepEqual(result, VerifiedHostArtifacts{}) {
				t.Errorf("unexpected partially verified result")
			}

			if calls != 0 {
				t.Errorf("unexpected executable verification calls = %d", calls)
			}
		})
	}
}

func TestVerifyHostArtifactsExecutableFailure(t *testing.T) {
	directory := completeVerificationDirectoryFixture(
		t,
		"",
		nil,
	)

	executableFailure := errors.New("synthetic executable verification failure")

	var acquired *os.Root
	calls := 0

	result, err := verifyHostArtifactsWith(
		directory,
		declaredVerificationRevisionFixture,
		func(
			root *os.Root,
			_ verifiedArtifact,
			_ declaredBuildMetadata,
			_ string,
		) error {
			acquired = root
			calls++

			if calls == 2 {
				return executableFailure
			}

			return nil
		},
	)

	if !errors.Is(err, executableFailure) {
		t.Errorf("unexpected verification error = %v", err)
	}

	if calls != 2 {
		t.Errorf("executable verification calls = %d, want 2", calls)
	}

	if !reflect.DeepEqual(result, VerifiedHostArtifacts{}) {
		t.Errorf("unexpected partially verified result")
	}

	if acquired != nil {
		if _, err := acquired.Stat("."); err == nil {
			t.Errorf("artifact directory handle was not released")
		}
	}
}

func TestVerifyHostArtifactsUnavailableDirectory(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "missing")

	result, err := VerifyHostArtifacts(
		directory,
		declaredVerificationRevisionFixture,
	)

	if !errors.Is(err, errArtifactDirectoryUnavailable) {
		t.Errorf("VerifyHostArtifacts() error = %v", err)
	}

	if !reflect.DeepEqual(result, VerifiedHostArtifacts{}) {
		t.Errorf("unexpected partially verified result")
	}
}

func TestVerifyHostArtifactsMissingManifest(t *testing.T) {
	result, err := VerifyHostArtifacts(
		t.TempDir(),
		declaredVerificationRevisionFixture,
	)

	if !errors.Is(err, errArtifactFileUnavailable) {
		t.Errorf("VerifyHostArtifacts() error = %v", err)
	}

	if !reflect.DeepEqual(result, VerifiedHostArtifacts{}) {
		t.Errorf("unexpected partially verified result")
	}
}

func TestVerifyHostArtifactsMissingEmbeddedMetadata(t *testing.T) {
	directory := completeVerificationDirectoryFixture(
		t,
		"",
		nil,
	)

	result, err := VerifyHostArtifacts(
		directory,
		declaredVerificationRevisionFixture,
	)

	if !errors.Is(err, errEmbeddedBuildMetadataUnavailable) {
		t.Errorf(
			"VerifyHostArtifacts() error = %v, want %v",
			err,
			errEmbeddedBuildMetadataUnavailable,
		)
	}

	if !reflect.DeepEqual(result, VerifiedHostArtifacts{}) {
		t.Errorf("unexpected partially verified result")
	}
}

func TestVerifyHostArtifactsMissingVerifier(t *testing.T) {
	directory := completeVerificationDirectoryFixture(
		t,
		"",
		nil,
	)

	result, err := verifyHostArtifactsWith(
		directory,
		declaredVerificationRevisionFixture,
		nil,
	)

	if !errors.Is(err, errInvalidEmbeddedBuildIdentity) {
		t.Errorf("verifyHostArtifactsWith() error = %v", err)
	}

	if !reflect.DeepEqual(result, VerifiedHostArtifacts{}) {
		t.Errorf("unexpected partially verified result")
	}
}

func TestVerifiedHostArtifactsZeroValue(t *testing.T) {
	var result VerifiedHostArtifacts

	if result.Directory() != "" ||
		result.SourceRevision() != "" ||
		result.SourceTree() != "" ||
		result.GoVersion() != "" ||
		result.ArtifactCount() != 0 {
		t.Errorf("unexpected nonempty zero value")
	}

	digest, ok := result.Digest("hyperv-connect-host.exe")

	if ok || digest != ([sha256.Size]byte{}) {
		t.Errorf("unexpected zero-value artifact digest")
	}
}
