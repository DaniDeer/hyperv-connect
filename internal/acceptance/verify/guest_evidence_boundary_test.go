package verify

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestVerifyGuestEvidenceBundleBoundaryCapacityRequired(t *testing.T) {
	directory := writeGuestEvidenceTestBundle(
		t, profile.ModeStandard,
	)

	value, err := verifyGuestEvidence(directory, profile.ModeCapacity)

	if value != (guestEvidenceObservation{}) ||
		!errors.Is(err, evidence.ErrEvidenceUnavailable) ||
		!errors.Is(err, errInvalidGuestEvidenceBundle) {
		t.Fatalf("standard evidence qualified as capacity: %+v, %v", value, err)
	}
}

func TestVerifyGuestEvidenceBundleBoundaryStandardScope(t *testing.T) {
	directory := writeGuestEvidenceTestBundle(
		t, profile.ModeCapacity,
	)

	for _, name := range []string{
		"network-capacity.log",
		"network-hold.log",
	} {
		if err := os.WriteFile(
			filepath.Join(directory, name),
			[]byte("invalid capacity evidence\n"),
			0600,
		); err != nil {
			t.Fatal(err)
		}
	}

	value, err := verifyGuestEvidence(directory, profile.ModeStandard)

	if err != nil || value != expectedGuestEvidenceTestObservation() {
		t.Fatalf("standard evidence = %+v, err = %v", value, err)
	}

	value, err = verifyGuestEvidence(directory, profile.ModeCapacity)

	if value != (guestEvidenceObservation{}) ||
		!errors.Is(err, errInvalidGuestNetworkEvidence) {
		t.Fatalf("invalid capacity evidence accepted: %+v, %v", value, err)
	}
}

func TestVerifyGuestEvidenceBundleBoundaryRecoveryDuration(t *testing.T) {
	tests := []struct {
		raw  string
		want time.Duration
	}{
		{"0", 0},
		{"119", 119 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			directory := writeGuestEvidenceTestBundle(
				t, profile.ModeCapacity,
			)

			content := strings.Replace(
				guestEvidenceTestRecovery,
				"17 seconds",
				tt.raw+" seconds",
				1,
			)

			if err := os.WriteFile(
				filepath.Join(directory, "recovery.tap"),
				[]byte(content),
				0600,
			); err != nil {
				t.Fatal(err)
			}

			value, err := verifyGuestEvidence(
				directory, profile.ModeCapacity,
			)

			want := expectedGuestEvidenceTestObservation()
			want.recoveryDuration = tt.want

			if err != nil || value != want {
				t.Fatalf("recovery observation = %+v, err = %v", value, err)
			}
		})
	}
}

func TestVerifyGuestEvidenceBundleBoundaryInvalidDirectory(t *testing.T) {
	directory := t.TempDir()

	for _, path := range []string{
		directory + string(os.PathSeparator) + ".",
		directory + "\x00",
		directory + "\n",
	} {
		value, err := verifyGuestEvidence(
			path, profile.ModeStandard,
		)

		if value != (guestEvidenceObservation{}) ||
			!errors.Is(err, errInvalidGuestEvidenceBundle) {
			t.Fatalf("invalid destination accepted: %+v, %v", value, err)
		}
	}
}

func TestVerifyGuestEvidenceBundleBoundaryReadOnly(t *testing.T) {
	directory := writeGuestEvidenceTestBundle(
		t, profile.ModeCapacity,
	)

	root, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	}()

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	type capturedEvidence struct {
		content string
		size    int64
		mode    os.FileMode
		mtime   time.Time
	}

	before := make(map[string]capturedEvidence, len(entries))

	for _, entry := range entries {
		content, err := root.ReadFile(entry.Name())
		if err != nil {
			t.Fatal(err)
		}

		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}

		before[entry.Name()] = capturedEvidence{
			content: string(content),
			size:    info.Size(),
			mode:    info.Mode(),
			mtime:   info.ModTime(),
		}
	}

	for range 2 {
		value, err := verifyGuestEvidence(
			directory, profile.ModeCapacity,
		)

		if err != nil || value != expectedGuestEvidenceTestObservation() {
			t.Fatalf("repeated verification = %+v, err = %v", value, err)
		}
	}

	after, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	if len(after) != len(before) {
		t.Fatal("verification changed the evidence directory")
	}

	for _, entry := range after {
		expected, ok := before[entry.Name()]
		if !ok {
			t.Fatalf("unexpected evidence file: %s", entry.Name())
		}

		content, err := root.ReadFile(entry.Name())
		if err != nil {
			t.Fatal(err)
		}

		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}

		if string(content) != expected.content ||
			info.Size() != expected.size ||
			info.Mode() != expected.mode ||
			!info.ModTime().Equal(expected.mtime) {
			t.Fatalf("verification modified evidence: %s", entry.Name())
		}
	}
}

func TestCorrelateGuestShutdownConsoleBoundaryActualDigest(t *testing.T) {
	directory := writeGuestEvidenceTestBundle(
		t, profile.ModeStandard,
	)

	console := []byte("{\"msg\":\"host.stopped\"}\n")
	digest := sha256.Sum256(console)

	content := strings.Replace(
		guestNetworkTestShutdown,
		guestNetworkTestDigest,
		hex.EncodeToString(digest[:]),
		1,
	)

	if err := os.WriteFile(
		filepath.Join(directory, "network-shutdown.log"),
		[]byte(content),
		0600,
	); err != nil {
		t.Fatal(err)
	}

	value, err := verifyGuestEvidence(
		directory, profile.ModeStandard,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := correlateGuestShutdownConsole(
		value.completion, digest,
	); err != nil {
		t.Fatal(err)
	}

	console[0] ^= 1
	changed := sha256.Sum256(console)

	if err := correlateGuestShutdownConsole(
		value.completion, changed,
	); !errors.Is(err, receipt.ErrReceiptMismatch) {
		t.Fatalf("changed host console accepted: %v", err)
	}
}

func TestCorrelateGuestShutdownConsoleBoundaryCanonicalDigest(t *testing.T) {
	completion := expectedGuestEvidenceTestObservation().completion
	digest := guestEvidenceTestConsoleDigest(t)

	completion.ConsoleSHA256 = strings.ToUpper(
		completion.ConsoleSHA256,
	)

	if err := correlateGuestShutdownConsole(
		completion, digest,
	); !errors.Is(err, receipt.ErrInvalidReceipt) {
		t.Fatalf("noncanonical receipt digest accepted: %v", err)
	}
}
