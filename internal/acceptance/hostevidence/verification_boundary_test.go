package hostevidence

import (
	"slices"
	"testing"
)

func TestVerifyHostEvidenceIndependentIdenticalFiles(t *testing.T) {
	t.Parallel()

	records := hostEvidenceTestLifecycleFixture()
	directory := t.TempDir()

	consolePath, expected := writeHostVerificationFixture(
		t, directory, "console.jsonl", records,
	)
	filePath, _ := writeHostVerificationFixture(
		t, directory, "file.jsonl", records,
	)

	verified, err := VerifyHostEvidence(consolePath, filePath)
	if err != nil {
		t.Fatalf("independent identical files rejected: %v", err)
	}

	if verified.RuntimeCount() != 2 {
		t.Fatal("incomplete verified runtime evidence")
	}

	if verified.ConsoleDigest() != expected ||
		verified.FileDigest() != expected {
		t.Fatal("unexpected verified file digest")
	}
}

func TestVerifyHostEvidenceFileFlowFailure(t *testing.T) {
	t.Parallel()

	consoleRecords := hostEvidenceTestLifecycleFixture()
	fileRecords := slices.Clone(consoleRecords)

	flowFixtureSetMetric(
		t, fileRecords, 2,
		"flow.active", "udp", "", "", 1,
	)

	directory := t.TempDir()

	consolePath, _ := writeHostVerificationFixture(
		t, directory, "console.jsonl", consoleRecords,
	)
	filePath, _ := writeHostVerificationFixture(
		t, directory, "file.jsonl", fileRecords,
	)

	assertHostVerificationRejected(
		t, consolePath, filePath, errInvalidHostFlowEvidence,
	)
}
