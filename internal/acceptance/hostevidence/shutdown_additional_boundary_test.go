package hostevidence

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

func TestVerifyHostShutdownAdditionalCheckUnavailableEvidence(t *testing.T) {
	directory := t.TempDir()

	path, _ := writeHostVerificationFixture(
		t,
		directory,
		"available.jsonl",
		shutdownProbeTestFixture(t),
	)

	unavailable := filepath.Join(directory, "unavailable.jsonl")

	tests := []struct {
		name        string
		consolePath string
		filePath    string
	}{
		{"missing console", unavailable, path},
		{"missing file", path, unavailable},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			verified, err := VerifyHostShutdownEvidenceWithAdditionalCheck(
				test.consolePath,
				test.filePath,
				shutdownProbeTestExpectation(),
				func(_ evidence.Snapshot) error {
					t.Fatal("additional check ran without both snapshots")
					return nil
				},
			)

			if err == nil || verified != (VerifiedHostShutdownEvidence{}) {
				t.Fatal("unavailable evidence accepted")
			}
		})
	}
}

func TestVerifyHostShutdownAdditionalCheckErrorContext(t *testing.T) {
	directory := t.TempDir()
	records := shutdownProbeTestFixture(t)

	consolePath, _ := writeHostVerificationFixture(
		t, directory, "console.jsonl", records,
	)

	filePath, _ := writeHostVerificationFixture(
		t, directory, "file.jsonl", records,
	)

	sentinel := errors.New("capacity verification failed")

	tests := []struct {
		name   string
		failAt int
		want   string
	}{
		{"console", 1, "console additional verification"},
		{"file", 2, "file additional verification"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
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

			if !errors.Is(err, sentinel) ||
				!strings.Contains(err.Error(), test.want) {
				t.Fatalf("incorrect additional error context: %v", err)
			}

			if verified != (VerifiedHostShutdownEvidence{}) {
				t.Fatal("partial verified evidence returned")
			}

			if calls != test.failAt {
				t.Fatalf("unexpected additional check count: %d", calls)
			}
		})
	}
}

func TestVerifyHostShutdownAdditionalCheckStandardEquivalence(t *testing.T) {
	directory := t.TempDir()
	records := shutdownProbeTestFixture(t)

	consolePath, _ := writeHostVerificationFixture(
		t, directory, "console.jsonl", records,
	)

	filePath, _ := writeHostVerificationFixture(
		t, directory, "file.jsonl", records,
	)

	expected := shutdownProbeTestExpectation()

	standard, err := VerifyHostShutdownEvidence(
		consolePath,
		filePath,
		expected,
	)
	if err != nil {
		t.Fatal(err)
	}

	additional, err := VerifyHostShutdownEvidenceWithAdditionalCheck(
		consolePath,
		filePath,
		expected,
		func(_ evidence.Snapshot) error {
			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if standard != additional {
		t.Fatal("additional composition changed standard verified evidence")
	}
}
