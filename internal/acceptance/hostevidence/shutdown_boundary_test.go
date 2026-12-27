package hostevidence

import (
	"errors"
	"os"
	"slices"
	"testing"
	"time"
)

func TestVerifyHostShutdownEvidenceObservedSnapshots(t *testing.T) {
	records := shutdownProbeTestFixture(t)
	directory := t.TempDir()

	consolePath, consoleDigest := writeHostVerificationFixture(
		t, directory, "console.jsonl", records,
	)

	filePath, fileDigest := writeHostVerificationFixture(
		t, directory, "file.jsonl", records,
	)

	console, file, err := readHostEvidenceSnapshots(
		consolePath,
		filePath,
	)
	if err != nil {
		t.Fatal(err)
	}

	// Verification must use the acquired snapshots, not the
	// original filesystem paths.
	if err := os.Remove(consolePath); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(filePath); err != nil {
		t.Fatal(err)
	}

	verified, err := verifyObservedShutdownEvidence(
		console,
		file,
		shutdownProbeTestExpectation(),
	)
	if err != nil {
		t.Fatalf("observed snapshot verification failed: %v", err)
	}

	if verified.HostEvidence().ConsoleDigest() != consoleDigest ||
		verified.HostEvidence().FileDigest() != fileDigest ||
		verified.ProbeCounters() != shutdownProbeTestCounters() {
		t.Fatal("observed snapshot result changed")
	}
}

func TestVerifyHostShutdownEvidenceRequiresGenericVerification(t *testing.T) {
	records := shutdownProbeTestFixture(t)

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

	got, err := VerifyHostShutdownEvidence(
		consolePath,
		filePath,
		shutdownProbeTestExpectation(),
	)

	if !errors.Is(err, errInvalidHostFlowEvidence) ||
		got != (VerifiedHostShutdownEvidence{}) {
		t.Fatalf("invalid generic evidence accepted: %+v, %v", got, err)
	}
}

func TestEvaluateShutdownProbeRequestRollback(t *testing.T) {
	expected := shutdownProbeTestExpectation()
	records := shutdownProbeTestFixture(t)

	baseline := flowFixtureIndex(
		t, records, 2,
		"metrics.snapshot", "trigger", "periodic",
	)

	records = slices.Insert(
		records,
		baseline+1,
		shutdownProbeTestMetric(
			t,
			expected.BaselineTime.Add(500*time.Millisecond),
			1, 1, 3, 2,
		),
		shutdownProbeTestMetric(
			t,
			expected.ReadinessAcceptedAt,
			0, 0, 2, 1,
		),
	)

	got, err := evaluateShutdownProbe(
		hostEvidenceTestSnapshot(t, records...),
		expected,
	)

	if !errors.Is(err, errInvalidShutdownProbe) ||
		got != (ShutdownProbeCounters{}) {
		t.Fatalf("request rollback accepted: %+v, %v", got, err)
	}
}

func TestEvaluateShutdownProbeInactiveBeforeRequest(t *testing.T) {
	expected := shutdownProbeTestExpectation()
	records := shutdownProbeTestFixture(t)

	shutdown := flowFixtureIndex(
		t, records, 0, "host.shutdown.requested", "", "",
	)

	records = slices.Insert(
		records,
		shutdown,
		shutdownProbeTestMetric(
			t,
			expected.ActiveTime.Add(time.Nanosecond),
			0, 1, 3, 2,
		),
	)

	got, err := evaluateShutdownProbe(
		hostEvidenceTestSnapshot(t, records...),
		expected,
	)

	if !errors.Is(err, errInvalidShutdownProbe) ||
		got != (ShutdownProbeCounters{}) {
		t.Fatalf("inactive shutdown probe accepted: %+v, %v", got, err)
	}
}

func TestVerifiedHostShutdownEvidenceZeroValue(t *testing.T) {
	var verified VerifiedHostShutdownEvidence

	if verified.HostEvidence() != (VerifiedHostEvidence{}) ||
		verified.ProbeCounters() != (ShutdownProbeCounters{}) {
		t.Fatal("zero result contains qualified shutdown observations")
	}
}
