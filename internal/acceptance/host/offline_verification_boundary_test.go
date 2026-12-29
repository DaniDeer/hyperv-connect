package host

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/exitevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func openOfflineHostBoundaryRoot(
	t *testing.T,
	directory string,
) *os.Root {
	t.Helper()

	root, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})

	return root
}

func TestVerifyOfflineHostEvidenceBoundaryInvalidDirectory(t *testing.T) {
	directory := t.TempDir()

	for _, value := range []string{
		"",
		"relative-directory",
		directory + string(filepath.Separator) + ".",
		directory + "\x00",
		directory + "\n",
	} {
		result, err := VerifyOfflineEvidence(
			value,
			profile.ModeStandard,
		)

		if result != (VerifiedOfflineHostEvidence{}) ||
			!errors.Is(err, errInvalidOfflineHostEvidence) {
			t.Fatalf("invalid directory accepted: %q, %v", value, err)
		}
	}
}

func TestVerifyOfflineHostEvidenceBoundaryExitDigestMismatch(t *testing.T) {
	directory, value := writeOfflineHostVerificationFixture(t, nil)
	root := openOfflineHostBoundaryRoot(t, directory)

	foreignDigest := strings.Repeat("f", 64)

	content := fmt.Sprintf(
		`{"schemaVersion":1,"exitCode":0,"consoleSHA256":%q}`+"\n",
		foreignDigest,
	)

	if err := root.WriteFile(
		value.consoleLog+".exit.json",
		[]byte(content),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	result, err := VerifyOfflineEvidence(
		directory,
		profile.ModeStandard,
	)

	if result != (VerifiedOfflineHostEvidence{}) ||
		!errors.Is(err, errInvalidOfflineHostEvidence) ||
		!errors.Is(err, exitevidence.ErrConsoleDigestMismatch) {
		t.Fatalf("foreign exit digest accepted: %v", err)
	}
}

func TestVerifyOfflineHostEvidenceBoundaryUnsuccessfulExit(t *testing.T) {
	directory, value := writeOfflineHostVerificationFixture(t, nil)
	root := openOfflineHostBoundaryRoot(t, directory)

	content := fmt.Sprintf(
		`{"schemaVersion":1,"exitCode":1,"consoleSHA256":%q}`+"\n",
		value.stopped.ConsoleSHA256,
	)

	if err := root.WriteFile(
		value.consoleLog+".exit.json",
		[]byte(content),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	result, err := VerifyOfflineEvidence(
		directory,
		profile.ModeStandard,
	)

	if result != (VerifiedOfflineHostEvidence{}) ||
		!errors.Is(err, errInvalidOfflineHostEvidence) ||
		!errors.Is(err, exitevidence.ErrInvalidExitResult) {
		t.Fatalf("unsuccessful exit accepted: %v", err)
	}
}

func TestVerifyOfflineHostEvidenceBoundaryCounterTolerance(t *testing.T) {
	directory, value := writeOfflineHostVerificationFixture(
		t,
		func(value *hostOfflineContext) {
			value.accepted.Counters.SentDatagrams++
			value.accepted.Counters.ReceivedDatagrams++
			value.accepted.Counters.SentBytes += 4096
			value.accepted.Counters.ReceivedBytes += 4096
		},
	)

	result, err := VerifyOfflineEvidence(
		directory,
		profile.ModeStandard,
	)

	if err != nil || result.Completion() != value.accepted {
		t.Fatalf("inclusive counter tolerance rejected: %v", err)
	}
}

func TestVerifyOfflineHostEvidenceBoundaryCounterToleranceExceeded(t *testing.T) {
	directory, _ := writeOfflineHostVerificationFixture(
		t,
		func(value *hostOfflineContext) {
			value.accepted.Counters.SentBytes += 4097
		},
	)

	result, err := VerifyOfflineEvidence(
		directory,
		profile.ModeStandard,
	)

	if result != (VerifiedOfflineHostEvidence{}) ||
		!errors.Is(err, errInvalidOfflineHostEvidence) {
		t.Fatalf("excessive counter difference accepted: %v", err)
	}
}

func TestVerifyOfflineHostEvidenceBoundaryReadOnly(t *testing.T) {
	directory, value := writeOfflineHostVerificationFixture(t, nil)
	root := openOfflineHostBoundaryRoot(t, directory)

	names := []string{
		hostOfflineContextFilename,
		value.consoleLog,
		value.fileLog,
		value.consoleLog + ".exit.json",
	}

	original := make(map[string][]byte, len(names))

	for _, name := range names {
		content, err := root.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}

		original[name] = content
	}

	first, err := VerifyOfflineEvidence(directory, profile.ModeStandard)
	if err != nil {
		t.Fatal(err)
	}

	second, err := VerifyOfflineEvidence(directory, profile.ModeStandard)
	if err != nil || second != first {
		t.Fatalf("repeated verification changed result: %v", err)
	}

	for _, name := range names {
		content, err := root.ReadFile(name)
		if err != nil || !bytes.Equal(content, original[name]) {
			t.Fatalf("verification modified %q: %v", name, err)
		}
	}

	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != len(names) {
		t.Fatalf("verification changed evidence directory: %v", err)
	}
}
