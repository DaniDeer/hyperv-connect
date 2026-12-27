package hostevidence

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestVerifyHostEvidenceValid(t *testing.T) {
	t.Parallel()

	consoleRecords := hostEvidenceTestLifecycleFixture()
	fileRecords := slices.Clone(consoleRecords)

	flowFixtureSetField(
		t,
		fileRecords,
		0,
		"time",
		`"2026-12-23T12:00:00Z"`,
	)

	directory := t.TempDir()

	consolePath, consoleDigest := writeHostVerificationFixture(
		t, directory, "console.jsonl", consoleRecords,
	)

	filePath, fileDigest := writeHostVerificationFixture(
		t, directory, "file.jsonl", fileRecords,
	)

	verified, err := VerifyHostEvidence(consolePath, filePath)
	if err != nil {
		t.Fatalf("VerifyHostEvidence() failed: %v", err)
	}

	if verified.InstanceID() != testHostInstanceID {
		t.Errorf("unexpected instance identity: %q", verified.InstanceID())
	}

	if verified.VMID() != testHostVMID {
		t.Errorf("unexpected VM identity: %q", verified.VMID())
	}

	if verified.RuntimeCount() != 2 {
		t.Errorf("RuntimeCount() = %d, want 2", verified.RuntimeCount())
	}

	if verified.ConsoleDigest() != consoleDigest {
		t.Error("console digest does not match the observed file")
	}

	if verified.FileDigest() != fileDigest {
		t.Error("file digest does not match the observed file")
	}

	if verified.ConsoleDigest() == verified.FileDigest() {
		t.Error("different observed bytes produced identical evidence digests")
	}
}

func TestVerifyHostEvidenceIndependentLifecycle(t *testing.T) {
	t.Parallel()

	consoleRecords := hostEvidenceTestLifecycleFixture()
	fileRecords := slices.Clone(consoleRecords)

	started := flowFixtureIndex(
		t, fileRecords, 0, "host.started", "", "",
	)

	stopped := flowFixtureIndex(
		t, fileRecords, 0, "host.stopped", "", "",
	)

	fileRecords[started], fileRecords[stopped] =
		fileRecords[stopped], fileRecords[started]

	directory := t.TempDir()

	consolePath, _ := writeHostVerificationFixture(
		t, directory, "console.jsonl", consoleRecords,
	)
	filePath, _ := writeHostVerificationFixture(
		t, directory, "file.jsonl", fileRecords,
	)

	assertHostVerificationRejected(t, consolePath, filePath, nil)
}

func TestVerifyHostEvidenceInvalidFlowMetrics(t *testing.T) {
	t.Parallel()

	records := hostEvidenceTestLifecycleFixture()

	flowFixtureSetMetric(
		t, records, 1,
		"flow.completed", "tcp", "outcome", "success", 0,
	)

	directory := t.TempDir()

	consolePath, _ := writeHostVerificationFixture(
		t, directory, "console.jsonl", records,
	)
	filePath, _ := writeHostVerificationFixture(
		t, directory, "file.jsonl", records,
	)

	assertHostVerificationRejected(
		t, consolePath, filePath, errInvalidHostFlowEvidence,
	)
}

func TestVerifyHostEvidenceInvalidDiagnostics(t *testing.T) {
	t.Parallel()

	records := hostEvidenceTestLifecycleFixture()

	index := flowFixtureIndex(
		t, records, 0, "host.started", "", "",
	)

	records = slices.Insert(
		records,
		index+1,
		hostEvidenceTestRecord("dependency.diagnostic", "ERROR", ""),
	)

	directory := t.TempDir()

	consolePath, _ := writeHostVerificationFixture(
		t, directory, "console.jsonl", records,
	)
	filePath, _ := writeHostVerificationFixture(
		t, directory, "file.jsonl", records,
	)

	assertHostVerificationRejected(t, consolePath, filePath, nil)
}

func TestVerifyHostEvidenceSinkMismatch(t *testing.T) {
	t.Parallel()

	consoleRecords := hostEvidenceTestLifecycleFixture()
	fileRecords := slices.Clone(consoleRecords)

	flowFixtureSetMetric(
		t, fileRecords, 1,
		"flow.completed", "tcp", "outcome", "success", 100,
	)

	directory := t.TempDir()

	consolePath, _ := writeHostVerificationFixture(
		t, directory, "console.jsonl", consoleRecords,
	)
	filePath, _ := writeHostVerificationFixture(
		t, directory, "file.jsonl", fileRecords,
	)

	assertHostVerificationRejected(
		t, consolePath, filePath, errMismatchedHostEvidence,
	)
}

func TestVerifyHostEvidenceIdenticalSource(t *testing.T) {
	t.Parallel()

	records := hostEvidenceTestLifecycleFixture()
	directory := t.TempDir()

	consolePath, _ := writeHostVerificationFixture(
		t, directory, "console.jsonl", records,
	)

	t.Run("identical path", func(t *testing.T) {
		assertHostVerificationRejected(
			t,
			consolePath,
			consolePath,
			errIdenticalHostEvidenceSource,
		)
	})

	t.Run("hardlink alias", func(t *testing.T) {
		aliasPath := filepath.Join(directory, "alias.jsonl")

		if err := os.Link(consolePath, aliasPath); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("hardlink creation unavailable: %v", err)
			}

			t.Fatal(err)
		}

		assertHostVerificationRejected(
			t,
			consolePath,
			aliasPath,
			errIdenticalHostEvidenceSource,
		)
	})
}

func TestVerifyHostEvidenceUnavailable(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()

	validPath, _ := writeHostVerificationFixture(
		t,
		directory,
		"valid.jsonl",
		hostEvidenceTestLifecycleFixture(),
	)

	missingPath := filepath.Join(directory, "missing.jsonl")
	emptyPath := filepath.Join(directory, "empty.jsonl")
	incompletePath := filepath.Join(directory, "incomplete.jsonl")

	if err := os.WriteFile(emptyPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(incompletePath, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		console string
		file    string
	}{
		{"missing console", missingPath, validPath},
		{"missing file", validPath, missingPath},
		{"empty console", emptyPath, validPath},
		{"empty file", validPath, emptyPath},
		{"incomplete console", incompletePath, validPath},
		{"incomplete file", validPath, incompletePath},
		{"relative console path", "console.jsonl", validPath},
		{"relative file path", validPath, "file.jsonl"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertHostVerificationRejected(
				t, tt.console, tt.file, nil,
			)
		})
	}
}

func TestVerifiedHostEvidenceZeroValue(t *testing.T) {
	t.Parallel()

	var verified VerifiedHostEvidence

	if verified.InstanceID() != "" ||
		verified.VMID() != "" ||
		verified.RuntimeCount() != 0 ||
		verified.ConsoleDigest() != ([sha256.Size]byte{}) ||
		verified.FileDigest() != ([sha256.Size]byte{}) {
		t.Fatal("zero verification result contains qualified identity")
	}
}

func assertHostVerificationRejected(
	t *testing.T,
	consolePath string,
	filePath string,
	expected error,
) {
	t.Helper()

	verified, err := VerifyHostEvidence(consolePath, filePath)
	if err == nil {
		t.Fatal("invalid host evidence accepted")
	}

	if expected != nil && !errors.Is(err, expected) {
		t.Fatalf("VerifyHostEvidence() error = %v, want %v", err, expected)
	}

	if verified != (VerifiedHostEvidence{}) {
		t.Fatal("failed verification returned partial qualified evidence")
	}
}

func writeHostVerificationFixture(
	t *testing.T,
	directory string,
	filename string,
	records []string,
) (string, [sha256.Size]byte) {
	t.Helper()

	data := []byte(strings.Join(records, "\n") + "\n")
	path := filepath.Join(directory, filename)

	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write host verification fixture: %v", err)
	}

	return path, sha256.Sum256(data)
}
