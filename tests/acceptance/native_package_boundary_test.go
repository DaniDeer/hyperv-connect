package acceptance_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/artifact"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/cli"
)

func TestNativeAcceptancePackageBoundaryCompleteManifest(t *testing.T) {
	directory, _ := nativePackageTestInputs(t)

	root := nativePackageTestRoot(t, directory)
	manifest := nativePackageTestManifest(t, root)

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != len(manifest)+1 {
		t.Fatal("package directory and checksum manifest disagree")
	}

	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			t.Fatalf("unexpected package entry type: %s", entry.Name())
		}

		if entry.Name() != "SHA256SUMS" && !manifest[entry.Name()] {
			t.Fatalf("unmanifested package entry: %s", entry.Name())
		}
	}
}

func TestNativeAcceptancePackageBoundaryWrongRevision(t *testing.T) {
	directory, revision := nativePackageTestInputs(t)

	foreign := strings.Repeat("f", 40)

	if foreign == revision {
		foreign = strings.Repeat("e", 40)
	}

	verified, err := artifact.VerifyHostArtifacts(directory, foreign)

	if err == nil ||
		verified.Directory() != "" ||
		verified.ArtifactCount() != 0 {
		t.Fatal("incorrect source revision accepted")
	}
}

func TestNativeAcceptancePackageBoundaryTamperedManifest(t *testing.T) {
	directory, revision := nativePackageTestInputs(t)

	original := nativePackageTestRoot(t, directory)

	content, err := original.ReadFile("SHA256SUMS")
	if err != nil {
		t.Fatal(err)
	}

	// Mutate only an isolated package copy, never the canonical archive.
	destination := t.TempDir()

	if err := os.CopyFS(destination, os.DirFS(directory)); err != nil {
		t.Fatal(err)
	}

	root := nativePackageTestRoot(t, destination)

	if len(content) == 0 {
		t.Fatal("empty checksum manifest")
	}

	if content[0] == '0' {
		content[0] = '1'
	} else {
		content[0] = '0'
	}

	if err := root.WriteFile("SHA256SUMS", content, 0o600); err != nil {
		t.Fatal(err)
	}

	verified, err := artifact.VerifyHostArtifacts(destination, revision)

	if err == nil ||
		verified.Directory() != "" ||
		verified.ArtifactCount() != 0 {
		t.Fatal("tampered package checksum accepted")
	}
}

func TestNativeAcceptancePackageBoundaryLinuxHelp(t *testing.T) {
	directory, _ := nativePackageTestInputs(t)

	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("packaged Linux executable requires linux/amd64")
	}

	for _, role := range []cli.Command{
		"",
		"host",
		"guest",
		"verify",
	} {
		t.Run(string(role), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(
				t.Context(),
				10*time.Second,
			)
			defer cancel()

			args := []string{"--help"}

			if role != "" {
				args = []string{string(role), "--help"}
			}

			// #nosec G204 -- Executes the test-owned canonical package binary.
			command := exec.CommandContext(
				ctx,
				filepath.Join(directory, "hyperv-connect-acceptance"),
				args...,
			)

			var stdout, stderr bytes.Buffer

			command.Stdout = &stdout
			command.Stderr = &stderr

			err := command.Run()

			if err != nil ||
				stdout.String() != nativeAcceptanceHelp(t, role) ||
				stderr.Len() != 0 {
				t.Fatalf("packaged native CLI help failed: %v", err)
			}
		})
	}
}
