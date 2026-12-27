package hostevidence

import (
	"errors"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

func TestVerifyHostShutdownAdditionalCheckValid(t *testing.T) {
	records := shutdownProbeTestFixture(t)
	directory := t.TempDir()

	consolePath, consoleDigest := writeHostVerificationFixture(
		t, directory, "console.jsonl", records,
	)

	filePath, fileDigest := writeHostVerificationFixture(
		t, directory, "file.jsonl", records,
	)

	console, err := evidence.ReadFinalSnapshot(consolePath)
	if err != nil {
		t.Fatal(err)
	}

	file, err := evidence.ReadFinalSnapshot(filePath)
	if err != nil {
		t.Fatal(err)
	}

	calls := 0

	verified, err := VerifyHostShutdownEvidenceWithAdditionalCheck(
		consolePath,
		filePath,
		shutdownProbeTestExpectation(),
		func(snapshot evidence.Snapshot) error {
			calls++

			switch calls {
			case 1:
				if !snapshot.SameSource(console) ||
					snapshot.Digest() != consoleDigest {
					t.Fatal("incorrect console observation")
				}
			case 2:
				if !snapshot.SameSource(file) ||
					snapshot.Digest() != fileDigest {
					t.Fatal("incorrect file observation")
				}
			default:
				t.Fatal("additional check called more than twice")
			}

			return nil
		},
	)

	if err != nil {
		t.Fatalf("valid additional verification rejected: %v", err)
	}

	if calls != 2 {
		t.Fatalf("additional check calls = %d, want 2", calls)
	}

	host := verified.HostEvidence()

	if host.InstanceID() != testHostInstanceID ||
		host.VMID() != testHostVMID ||
		host.RuntimeCount() != 2 ||
		host.ConsoleDigest() != consoleDigest ||
		host.FileDigest() != fileDigest {
		t.Fatal("verified evidence identities were not preserved")
	}

	if verified.ProbeCounters() != shutdownProbeTestCounters() {
		t.Fatal("verified shutdown probe counters were not preserved")
	}
}

func TestVerifyHostShutdownAdditionalCheckAcquiredSnapshots(t *testing.T) {
	records := shutdownProbeTestFixture(t)
	directory := t.TempDir()

	consolePath, consoleDigest := writeHostVerificationFixture(
		t, directory, "console.jsonl", records,
	)

	filePath, fileDigest := writeHostVerificationFixture(
		t, directory, "file.jsonl", records,
	)

	calls := 0

	verified, err := VerifyHostShutdownEvidenceWithAdditionalCheck(
		consolePath,
		filePath,
		shutdownProbeTestExpectation(),
		func(snapshot evidence.Snapshot) error {
			calls++

			switch calls {
			case 1:
				if snapshot.Digest() != consoleDigest {
					t.Fatal("incorrect initial console digest")
				}

				// Changing the underlying file must not affect
				// the already acquired final snapshot.
				return os.WriteFile(
					filePath,
					[]byte("changed evidence\n"),
					0o600,
				)
			case 2:
				if snapshot.Digest() != fileDigest {
					t.Fatal("final file evidence was acquired again")
				}
			default:
				t.Fatal("unexpected additional check")
			}

			return nil
		},
	)

	if err != nil {
		t.Fatalf("acquired snapshot verification failed: %v", err)
	}

	if calls != 2 {
		t.Fatalf("additional check calls = %d, want 2", calls)
	}

	if verified.HostEvidence().ConsoleDigest() != consoleDigest ||
		verified.HostEvidence().FileDigest() != fileDigest {
		t.Fatal("verified result did not retain acquired digests")
	}
}

func TestVerifyHostShutdownAdditionalCheckFailure(t *testing.T) {
	sentinel := errors.New("additional evidence rejected")

	tests := []struct {
		name   string
		failAt int
	}{
		{"console failure", 1},
		{"file failure", 2},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			records := shutdownProbeTestFixture(t)
			directory := t.TempDir()

			consolePath, _ := writeHostVerificationFixture(
				t, directory, "console.jsonl", records,
			)

			filePath, _ := writeHostVerificationFixture(
				t, directory, "file.jsonl", records,
			)

			calls := 0

			verified, err := VerifyHostShutdownEvidenceWithAdditionalCheck(
				consolePath,
				filePath,
				shutdownProbeTestExpectation(),
				func(_ evidence.Snapshot) error {
					calls++

					if calls == test.failAt {
						return sentinel
					}

					return nil
				},
			)

			if !errors.Is(err, sentinel) {
				t.Fatalf("additional verification error = %v", err)
			}

			if verified != (VerifiedHostShutdownEvidence{}) {
				t.Fatal("partial verified evidence returned")
			}

			if calls != test.failAt {
				t.Fatalf(
					"additional checks = %d, want %d",
					calls,
					test.failAt,
				)
			}
		})
	}
}

func TestVerifyHostShutdownAdditionalCheckNil(t *testing.T) {
	records := shutdownProbeTestFixture(t)
	directory := t.TempDir()

	consolePath, _ := writeHostVerificationFixture(
		t, directory, "console.jsonl", records,
	)

	filePath, _ := writeHostVerificationFixture(
		t, directory, "file.jsonl", records,
	)

	verified, err := VerifyHostShutdownEvidenceWithAdditionalCheck(
		consolePath,
		filePath,
		shutdownProbeTestExpectation(),
		nil,
	)

	if err == nil || verified != (VerifiedHostShutdownEvidence{}) {
		t.Fatal("missing mandatory additional check accepted")
	}
}

func TestVerifyHostShutdownAdditionalCheckInvalidGenericEvidence(t *testing.T) {
	path, _ := writeHostVerificationFixture(
		t,
		t.TempDir(),
		"console.jsonl",
		shutdownProbeTestFixture(t),
	)

	verified, err := VerifyHostShutdownEvidenceWithAdditionalCheck(
		path,
		path,
		shutdownProbeTestExpectation(),
		func(_ evidence.Snapshot) error {
			t.Fatal("additional check ran before generic verification")
			return nil
		},
	)

	if err == nil || verified != (VerifiedHostShutdownEvidence{}) {
		t.Fatal("invalid generic evidence accepted")
	}
}

func TestVerifyHostShutdownAdditionalCheckInvalidExpectation(t *testing.T) {
	records := shutdownProbeTestFixture(t)
	directory := t.TempDir()

	consolePath, _ := writeHostVerificationFixture(
		t, directory, "console.jsonl", records,
	)

	filePath, _ := writeHostVerificationFixture(
		t, directory, "file.jsonl", records,
	)

	verified, err := VerifyHostShutdownEvidenceWithAdditionalCheck(
		consolePath,
		filePath,
		ShutdownExpectation{},
		func(_ evidence.Snapshot) error {
			t.Fatal("additional check ran with invalid expectation")
			return nil
		},
	)

	if err == nil || verified != (VerifiedHostShutdownEvidence{}) {
		t.Fatal("invalid shutdown expectation accepted")
	}
}

func TestVerifyHostShutdownAdditionalCheckInvalidShutdownEvidence(t *testing.T) {
	expected := shutdownProbeTestExpectation()

	consoleRecords := shutdownProbeTestFixture(t)
	fileRecords := slices.Clone(consoleRecords)

	baseline := flowFixtureIndex(
		t,
		fileRecords,
		2,
		"metrics.snapshot",
		"trigger",
		"periodic",
	)

	flowFixtureSetField(
		t,
		fileRecords,
		baseline+1,
		"time",
		strconv.Quote(
			expected.ActiveTime.Add(time.Nanosecond).
				Format(time.RFC3339Nano),
		),
	)

	directory := t.TempDir()

	consolePath, _ := writeHostVerificationFixture(
		t, directory, "console.jsonl", consoleRecords,
	)

	filePath, _ := writeHostVerificationFixture(
		t, directory, "file.jsonl", fileRecords,
	)

	// The mutation must preserve generic evidence equivalence
	// while invalidating exact shutdown probe correlation.
	if _, err := VerifyHostEvidence(consolePath, filePath); err != nil {
		t.Fatalf("invalid generic evidence fixture: %v", err)
	}

	verified, err := VerifyHostShutdownEvidenceWithAdditionalCheck(
		consolePath,
		filePath,
		expected,
		func(_ evidence.Snapshot) error {
			t.Fatal("additional check ran before shutdown verification")
			return nil
		},
	)

	if err == nil || verified != (VerifiedHostShutdownEvidence{}) {
		t.Fatal("uncorrelated shutdown evidence accepted")
	}
}
