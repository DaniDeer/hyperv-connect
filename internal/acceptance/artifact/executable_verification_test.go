package artifact

import (
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"runtime/debug"
	"testing"
)

func executableVerificationPEFixture() string {
	return string(windowsExecutableFixture(
		0x8664,
		0x020b,
		0x0002,
	))
}

func TestVerifyExecutableArtifactValid(t *testing.T) {
	tests := []struct {
		filename    string
		packagePath string
	}{
		{
			filename:    "hyperv-connect-host.exe",
			packagePath: "github.com/DaniDeer/hyperv-connect/cmd/host",
		},
		{
			filename:    "hyperv-connect-acceptance.exe",
			packagePath: "github.com/DaniDeer/hyperv-connect/cmd/acceptance",
		},
		{
			filename:    "hyperv-connect-host.test.exe",
			packagePath: "github.com/DaniDeer/hyperv-connect/cmd/host",
		},
		{
			filename:    "hyperv-connect-gateway.test.exe",
			packagePath: "github.com/DaniDeer/hyperv-connect/internal/gateway.test",
		},
		{
			filename:    "hyperv-connect-dependencylog.test.exe",
			packagePath: "github.com/DaniDeer/hyperv-connect/internal/dependencylog.test",
		},
	}

	for _, test := range tests {
		t.Run(test.filename, func(t *testing.T) {
			root, _, artifact := declaredVerificationArtifactFixture(
				t,
				test.filename,
				executableVerificationPEFixture(),
			)

			declared := embeddedDeclaredIdentityFixture()

			metadata := executableBuildIdentityFixture()
			metadata.Path = test.packagePath

			var acquired *os.File
			calls := 0

			err := verifyExecutableArtifactWith(
				root,
				artifact,
				declared,
				declared.sourceRevision,
				func(reader io.ReaderAt) (*debug.BuildInfo, error) {
					calls++

					file, ok := reader.(*os.File)
					if !ok {
						t.Errorf("unexpected metadata reader type")
						return nil, errEmbeddedBuildMetadataUnavailable
					}

					acquired = file

					info, err := file.Stat()
					if err != nil {
						return nil, err
					}

					if !os.SameFile(info, artifact.info) {
						t.Errorf("unexpected executable file identity")
					}

					return metadata, nil
				},
			)

			if err != nil {
				t.Fatalf("verifyExecutableArtifactWith() failed: %v", err)
			}

			if calls != 1 {
				t.Errorf("metadata read calls = %d, want 1", calls)
			}

			if acquired == nil {
				t.Fatal("executable file handle unavailable")
			}

			assertAcquisitionHandleClosed(t, acquired)

			if _, err := root.Stat("."); err != nil {
				t.Errorf("artifact directory ownership lost: %v", err)
			}
		})
	}
}

func TestVerifyExecutableArtifactInvalid(t *testing.T) {
	readFailure := errors.New("synthetic metadata read failure")

	tests := []struct {
		name          string
		filename      string
		invalidPE     bool
		missingReader bool
		readError     error
		mutate        func(*verifiedArtifact, *debug.BuildInfo)
		wantCalls     int
		want          error
	}{
		{
			name:     "unknown executable role",
			filename: "unknown.exe",
			want:     errUnknownExecutableRole,
		},
		{
			name:     "noncanonical executable filename",
			filename: "HYPERV-CONNECT-HOST.EXE",
			want:     errUnknownExecutableRole,
		},
		{
			name:      "invalid executable format",
			invalidPE: true,
			want:      errInvalidWindowsExecutable,
		},
		{
			name:          "missing metadata reader",
			missingReader: true,
			want:          errEmbeddedBuildMetadataUnavailable,
		},
		{
			name:      "metadata read failure",
			readError: readFailure,
			wantCalls: 1,
			want:      readFailure,
		},
		{
			name: "unexpected Go toolchain version",
			mutate: func(_ *verifiedArtifact, metadata *debug.BuildInfo) {
				metadata.GoVersion = "go1.1.1"
			},
			wantCalls: 1,
			want:      errUnexpectedEmbeddedGoVersion,
		},
		{
			name: "unexpected executable package",
			mutate: func(_ *verifiedArtifact, metadata *debug.BuildInfo) {
				metadata.Path = "github.com/DaniDeer/hyperv-connect/cmd/acceptance"
			},
			wantCalls: 1,
			want:      errUnexpectedExecutablePackage,
		},
		{
			name: "missing verified artifact identity",
			mutate: func(artifact *verifiedArtifact, _ *debug.BuildInfo) {
				artifact.info = nil
			},
			want: errArtifactFileChanged,
		},
		{
			name: "unexpected artifact digest",
			mutate: func(artifact *verifiedArtifact, _ *debug.BuildInfo) {
				artifact.digest = sha256.Sum256([]byte("unexpected"))
			},
			want: errArtifactChecksumMismatch,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			filename := test.filename
			if filename == "" {
				filename = "hyperv-connect-host.exe"
			}

			content := executableVerificationPEFixture()
			if test.invalidPE {
				content = "invalid executable"
			}

			root, _, artifact := declaredVerificationArtifactFixture(
				t,
				filename,
				content,
			)

			declared := embeddedDeclaredIdentityFixture()

			metadata := executableBuildIdentityFixture()
			metadata.Path = "github.com/DaniDeer/hyperv-connect/cmd/host"

			if test.mutate != nil {
				test.mutate(&artifact, metadata)
			}

			var acquired *os.File
			calls := 0

			reader := embeddedMetadataReader(
				func(source io.ReaderAt) (*debug.BuildInfo, error) {
					calls++

					acquired, _ = source.(*os.File)

					if test.readError != nil {
						return nil, test.readError
					}

					return metadata, nil
				},
			)

			if test.missingReader {
				reader = nil
			}

			err := verifyExecutableArtifactWith(
				root,
				artifact,
				declared,
				declared.sourceRevision,
				reader,
			)

			if !errors.Is(err, test.want) {
				t.Errorf(
					"verifyExecutableArtifactWith() error = %v, want %v",
					err,
					test.want,
				)
			}

			if calls != test.wantCalls {
				t.Errorf(
					"metadata read calls = %d, want %d",
					calls,
					test.wantCalls,
				)
			}

			if acquired != nil {
				assertAcquisitionHandleClosed(t, acquired)
			}

			if _, err := root.Stat("."); err != nil {
				t.Errorf("artifact directory ownership lost: %v", err)
			}
		})
	}
}

func TestVerifyExecutableArtifactMissingEmbeddedMetadata(t *testing.T) {
	root, _, artifact := declaredVerificationArtifactFixture(
		t,
		"hyperv-connect-host.exe",
		executableVerificationPEFixture(),
	)

	declared := embeddedDeclaredIdentityFixture()

	err := verifyExecutableArtifact(
		root,
		artifact,
		declared,
		declared.sourceRevision,
	)

	if !errors.Is(err, errEmbeddedBuildMetadataUnavailable) {
		t.Errorf(
			"verifyExecutableArtifact() error = %v, want %v",
			err,
			errEmbeddedBuildMetadataUnavailable,
		)
	}
}

func TestVerifyExecutableArtifactChanged(t *testing.T) {
	root, directory, artifact := declaredVerificationArtifactFixture(
		t,
		"hyperv-connect-host.exe",
		executableVerificationPEFixture(),
	)

	declared := embeddedDeclaredIdentityFixture()

	metadata := executableBuildIdentityFixture()
	metadata.Path = "github.com/DaniDeer/hyperv-connect/cmd/host"

	err := verifyExecutableArtifactWith(
		root,
		artifact,
		declared,
		declared.sourceRevision,
		func(_ io.ReaderAt) (*debug.BuildInfo, error) {
			writeArtifactFileFixture(
				t,
				directory,
				"hyperv-connect-host.exe",
				"changed executable",
			)

			return metadata, nil
		},
	)

	if !errors.Is(err, errArtifactFileChanged) {
		t.Errorf(
			"verifyExecutableArtifactWith() error = %v, want %v",
			err,
			errArtifactFileChanged,
		)
	}
}
