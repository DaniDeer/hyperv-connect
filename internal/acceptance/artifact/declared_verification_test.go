package artifact

import (
	"crypto/sha256"
	"errors"
	"os"
	"strings"
	"testing"
)

const declaredVerificationRevisionFixture = "d71cdb8aa755ea1ff62c0084a77db399c0c1da0a"

const declaredVerificationContentFixture = `Source revision: d71cdb8aa755ea1ff62c0084a77db399c0c1da0a
Source tree: de7bd80cd2958a7e9916e804e8241ce059217625
Source state: clean
Branch: detached
Build timestamp: 2026-12-23T15:23:31Z
Target: windows/amd64
CGO_ENABLED: 0
go version go1.26.12 linux/amd64

=== Module graph ===
example.org/dependency v1.0.0
`

func declaredVerificationArtifactFixture(
	t *testing.T,
	filename string,
	content string,
) (*os.Root, string, verifiedArtifact) {
	t.Helper()

	directory := t.TempDir()

	writeArtifactFileFixture(
		t,
		directory,
		filename,
		content,
	)

	root := artifactFileRootFixture(t, directory)

	info, err := root.Stat(filename)
	if err != nil {
		t.Fatalf("inspect fixture identity: %v", err)
	}

	return root, directory, verifiedArtifact{
		filename: filename,
		digest:   sha256.Sum256([]byte(content)),
		info:     info,
	}
}

func TestVerifyDeclaredBuildMetadataValid(t *testing.T) {
	root, _, artifact := declaredVerificationArtifactFixture(
		t,
		"build-info.txt",
		declaredVerificationContentFixture,
	)

	metadata, err := verifyDeclaredBuildMetadata(
		root,
		artifact,
		declaredVerificationRevisionFixture,
	)
	if err != nil {
		t.Fatalf("verifyDeclaredBuildMetadata() failed: %v", err)
	}

	expected := declaredBuildMetadata{
		sourceRevision: declaredVerificationRevisionFixture,
		sourceTree:     "de7bd80cd2958a7e9916e804e8241ce059217625",
		sourceState:    "clean",
		target:         "windows/amd64",
		cgoEnabled:     "0",
		goVersion:      "go1.26.12",
	}

	if metadata != expected {
		t.Errorf("metadata = %+v, want %+v", metadata, expected)
	}

	if _, err := root.Stat("."); err != nil {
		t.Errorf("artifact directory ownership lost: %v", err)
	}
}

func TestVerifyDeclaredBuildMetadataInvalid(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		content  string
		revision string
		mutate   func(*verifiedArtifact)
		want     error
	}{
		{
			name:     "unexpected artifact filename",
			filename: "other.txt",
			content:  declaredVerificationContentFixture,
			revision: declaredVerificationRevisionFixture,
			want:     errUnexpectedBuildMetadataArtifact,
		},
		{
			name:     "noncanonical artifact filename",
			filename: "BUILD-INFO.TXT",
			content:  declaredVerificationContentFixture,
			revision: declaredVerificationRevisionFixture,
			want:     errUnexpectedBuildMetadataArtifact,
		},
		{
			name:     "malformed build metadata",
			filename: "build-info.txt",
			content:  "invalid build metadata\n",
			revision: declaredVerificationRevisionFixture,
			want:     errInvalidBuildMetadata,
		},
		{
			name:     "unexpected source revision",
			filename: "build-info.txt",
			content:  declaredVerificationContentFixture,
			revision: strings.Repeat("a", 40),
			want:     errUnexpectedSourceRevision,
		},
		{
			name:     "invalid expected revision",
			filename: "build-info.txt",
			content:  declaredVerificationContentFixture,
			revision: "invalid",
			want:     errInvalidExpectedRevision,
		},
		{
			name:     "unclean build source",
			filename: "build-info.txt",
			content: strings.Replace(
				declaredVerificationContentFixture,
				"Source state: clean",
				"Source state: dirty",
				1,
			),
			revision: declaredVerificationRevisionFixture,
			want:     errUncleanBuildSource,
		},
		{
			name:     "missing verified file identity",
			filename: "build-info.txt",
			content:  declaredVerificationContentFixture,
			revision: declaredVerificationRevisionFixture,
			mutate: func(artifact *verifiedArtifact) {
				artifact.info = nil
			},
			want: errArtifactFileChanged,
		},
		{
			name:     "unexpected artifact checksum",
			filename: "build-info.txt",
			content:  declaredVerificationContentFixture,
			revision: declaredVerificationRevisionFixture,
			mutate: func(artifact *verifiedArtifact) {
				artifact.digest = sha256.Sum256([]byte("unexpected"))
			},
			want: errArtifactChecksumMismatch,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root, _, artifact := declaredVerificationArtifactFixture(
				t,
				test.filename,
				test.content,
			)

			if test.mutate != nil {
				test.mutate(&artifact)
			}

			metadata, err := verifyDeclaredBuildMetadata(
				root,
				artifact,
				test.revision,
			)

			if !errors.Is(err, test.want) {
				t.Errorf(
					"verifyDeclaredBuildMetadata() error = %v, want %v",
					err,
					test.want,
				)
			}

			if metadata != (declaredBuildMetadata{}) {
				t.Errorf("unexpected partial metadata result")
			}

			if _, err := root.Stat("."); err != nil {
				t.Errorf("artifact directory ownership lost: %v", err)
			}
		})
	}
}

func TestVerifyDeclaredBuildMetadataChanged(t *testing.T) {
	root, directory, artifact := declaredVerificationArtifactFixture(
		t,
		"build-info.txt",
		declaredVerificationContentFixture,
	)

	writeArtifactFileFixture(
		t,
		directory,
		"build-info.txt",
		declaredVerificationContentFixture+"changed\n",
	)

	metadata, err := verifyDeclaredBuildMetadata(
		root,
		artifact,
		declaredVerificationRevisionFixture,
	)

	if !errors.Is(err, errArtifactFileChanged) {
		t.Errorf(
			"verifyDeclaredBuildMetadata() error = %v, want %v",
			err,
			errArtifactFileChanged,
		)
	}

	if metadata != (declaredBuildMetadata{}) {
		t.Errorf("unexpected partial metadata result")
	}
}
