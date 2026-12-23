package artifact

import (
	"crypto/sha256"
	"errors"
	"os"
	"strings"
	"testing"
)

const acquiredManifestFixture = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad  first.exe\n" +
	"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855  second.txt\n"

func TestLoadChecksumManifestValid(t *testing.T) {
	directory := t.TempDir()

	writeArtifactFileFixture(
		t,
		directory,
		"SHA256SUMS",
		acquiredManifestFixture,
	)

	root := artifactFileRootFixture(t, directory)

	entries, err := loadChecksumManifest(root)
	if err != nil {
		t.Fatalf("loadChecksumManifest() failed: %v", err)
	}

	if len(entries) != 2 {
		t.Fatalf("manifest entries = %d, want 2", len(entries))
	}

	expected := []manifestEntry{
		{
			filename: "first.exe",
			digest:   sha256.Sum256([]byte("abc")),
		},
		{
			filename: "second.txt",
			digest:   sha256.Sum256(nil),
		},
	}

	for i, entry := range entries {
		if entry != expected[i] {
			t.Errorf(
				"manifest entry %d = %+v, want %+v",
				i,
				entry,
				expected[i],
			)
		}
	}

	if _, err := root.Stat("."); err != nil {
		t.Fatalf("artifact directory ownership lost: %v", err)
	}
}

func TestLoadChecksumManifestInvalid(t *testing.T) {
	tests := []struct {
		name    string
		content string
		missing bool
		want    error
	}{
		{
			name:    "missing manifest",
			missing: true,
			want:    errArtifactFileUnavailable,
		},
		{
			name: "empty manifest",
			want: errInvalidChecksumManifest,
		},
		{
			name:    "malformed manifest",
			content: "invalid checksum entry\n",
			want:    errInvalidChecksumManifest,
		},
		{
			name: "valid entry followed by malformed entry",
			content: acquiredManifestFixture +
				"invalid checksum entry\n",
			want: errInvalidChecksumManifest,
		},
		{
			name: "duplicate manifest entry",
			content: acquiredManifestFixture +
				acquiredManifestFixture,
			want: errDuplicateManifestEntry,
		},
		{
			name:    "manifest self reference",
			content: "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad  SHA256SUMS\n",
			want:    errManifestSelfReference,
		},
		{
			name:    "oversized manifest",
			content: strings.Repeat("x", maxChecksumManifestBytes+1),
			want:    errChecksumManifestTooLarge,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()

			if !test.missing {
				writeArtifactFileFixture(
					t,
					directory,
					"SHA256SUMS",
					test.content,
				)
			}

			root := artifactFileRootFixture(
				t,
				directory,
			)

			entries, err := loadChecksumManifest(root)

			if !errors.Is(err, test.want) {
				t.Errorf(
					"loadChecksumManifest() error = %v, want %v",
					err,
					test.want,
				)
			}

			if entries != nil {
				t.Errorf("unexpected partial manifest result")
			}

			if _, err := root.Stat("."); err != nil {
				t.Errorf("artifact directory ownership lost: %v", err)
			}
		})
	}
}

func TestLoadChecksumManifestUnavailableRoot(t *testing.T) {
	entries, err := loadChecksumManifest(nil)

	if !errors.Is(err, errArtifactFileUnavailable) {
		t.Errorf("loadChecksumManifest() error = %v", err)
	}

	if entries != nil {
		t.Errorf("unexpected partial manifest result")
	}
}

func TestLoadChecksumManifestLifecycle(t *testing.T) {
	cleanupFailure := errors.New("synthetic cleanup failure")

	tests := []struct {
		name       string
		content    string
		closeError error
		want       error
	}{
		{
			name:    "successful acquisition",
			content: acquiredManifestFixture,
		},
		{
			name:       "cleanup failure",
			content:    acquiredManifestFixture,
			closeError: cleanupFailure,
			want:       errArtifactCloseFailure,
		},
		{
			name:    "primary parse failure",
			content: "invalid manifest\n",
			want:    errInvalidChecksumManifest,
		},
		{
			name:       "parse failure preserved during cleanup failure",
			content:    "invalid manifest\n",
			closeError: cleanupFailure,
			want:       errInvalidChecksumManifest,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()

			writeArtifactFileFixture(
				t,
				directory,
				"SHA256SUMS",
				test.content,
			)

			root := artifactFileRootFixture(
				t,
				directory,
			)

			var acquired *os.File
			closeCalls := 0

			entries, err := loadChecksumManifestWith(
				root,
				func(file *os.File) error {
					acquired = file
					closeCalls++

					if err := file.Close(); err != nil {
						return err
					}

					return test.closeError
				},
			)

			if !errors.Is(err, test.want) {
				t.Errorf(
					"loadChecksumManifestWith() error = %v, want %v",
					err,
					test.want,
				)
			}

			if closeCalls != 1 {
				t.Errorf(
					"file close calls = %d, want 1",
					closeCalls,
				)
			}

			if acquired != nil {
				assertAcquisitionHandleClosed(
					t,
					acquired,
				)
			}

			if test.want != nil {
				if entries != nil {
					t.Errorf("unexpected partial manifest result")
				}
			} else if len(entries) != 2 {
				t.Errorf("manifest entries = %d, want 2", len(entries))
			}

			if _, err := root.Stat("."); err != nil {
				t.Errorf("artifact directory ownership lost: %v", err)
			}
		})
	}
}

func TestLoadChecksumManifestMissingCleanup(t *testing.T) {
	directory := t.TempDir()

	writeArtifactFileFixture(
		t,
		directory,
		"SHA256SUMS",
		acquiredManifestFixture,
	)

	root := artifactFileRootFixture(t, directory)

	entries, err := loadChecksumManifestWith(root, nil)

	if !errors.Is(err, errArtifactCloseFailure) {
		t.Errorf("loadChecksumManifestWith() error = %v", err)
	}

	if entries != nil {
		t.Errorf("unexpected partial manifest result")
	}
}
