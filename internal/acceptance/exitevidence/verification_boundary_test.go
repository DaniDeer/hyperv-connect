package exitevidence

import (
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

func TestVerifyExitEvidenceBoundaryMaximumReportSize(t *testing.T) {
	digest := exitReportTestDigest()

	content := exitVerificationDocument(
		"1", "0", hex.EncodeToString(digest[:]),
	)

	content += strings.Repeat(" ", 4096-len(content))

	console := writeExitVerificationFixture(t, content)

	if err := Verify(console, digest); err != nil {
		t.Fatalf("maximum-sized report rejected: %v", err)
	}

	oversized := writeExitVerificationFixture(t, content+" ")

	if err := Verify(oversized, digest); !errors.Is(
		err, evidence.ErrInvalidSnapshotSize,
	) {
		t.Fatalf("oversized report accepted: %v", err)
	}
}

func TestVerifyExitEvidenceBoundaryInvalidExitNumbers(t *testing.T) {
	digest := exitReportTestDigest()
	hash := hex.EncodeToString(digest[:])

	for _, value := range []string{
		"-1",
		"-0",
		"0e0",
		"0.00",
		"18446744073709551616",
	} {
		t.Run(value, func(t *testing.T) {
			console := writeExitVerificationFixture(
				t,
				exitVerificationDocument("1", value, hash),
			)

			if err := Verify(console, digest); !errors.Is(
				err, ErrInvalidExitReport,
			) {
				t.Fatalf("invalid exit number accepted: %v", err)
			}
		})
	}
}

func TestVerifyExitEvidenceBoundaryValidHexRepresentations(t *testing.T) {
	digest := exitReportTestDigest()
	lower := hex.EncodeToString(digest[:])

	mixed := strings.ToUpper(lower[:32]) + lower[32:]

	console := writeExitVerificationFixture(
		t,
		exitVerificationDocument("1", "0", mixed),
	)

	if err := Verify(console, digest); err != nil {
		t.Fatalf("equivalent hexadecimal digest rejected: %v", err)
	}
}

func TestVerifyExitEvidenceBoundaryDirectoryReport(t *testing.T) {
	console := filepath.Join(t.TempDir(), "host.log")

	if err := os.Mkdir(console+".exit.json", 0o700); err != nil {
		t.Fatal(err)
	}

	if err := Verify(console, exitReportTestDigest()); !errors.Is(
		err, evidence.ErrEvidenceUnavailable,
	) {
		t.Fatalf("directory accepted as exit evidence: %v", err)
	}
}

func TestVerifyExitEvidenceBoundarySymbolicLink(t *testing.T) {
	digest := exitReportTestDigest()

	target := writeExitVerificationFixture(
		t,
		exitVerificationDocument(
			"1", "0", hex.EncodeToString(digest[:]),
		),
	)

	console := filepath.Join(t.TempDir(), "host.log")

	if err := os.Symlink(
		target+".exit.json",
		console+".exit.json",
	); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symbolic links unavailable: %v", err)
		}

		t.Fatal(err)
	}

	if err := Verify(console, digest); !errors.Is(
		err, evidence.ErrEvidenceUnavailable,
	) {
		t.Fatalf("symbolic link accepted as exit evidence: %v", err)
	}
}

func TestVerifyExitEvidenceBoundaryReadOnly(t *testing.T) {
	digest := exitReportTestDigest()

	content := exitVerificationDocument(
		"1", "0", hex.EncodeToString(digest[:]),
	)

	console := writeExitVerificationFixture(t, content)
	path := console + ".exit.json"

	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	for range 3 {
		if err := Verify(console, digest); err != nil {
			t.Fatal(err)
		}
	}

	foreign := digest
	foreign[0] ^= 0xff

	if err := Verify(console, foreign); !errors.Is(
		err, ErrConsoleDigestMismatch,
	) {
		t.Fatalf("foreign digest accepted: %v", err)
	}

	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	// #nosec G304 -- Reads a fixed test-owned evidence file.
	actual, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if !os.SameFile(before, after) ||
		!before.ModTime().Equal(after.ModTime()) ||
		before.Size() != after.Size() ||
		!bytes.Equal(actual, []byte(content)) {
		t.Fatal("verification modified the supplied evidence")
	}

	if _, err := os.Stat(console); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("verification created console evidence: %v", err)
	}
}

func TestVerifyExitEvidenceBoundaryFreshObservation(t *testing.T) {
	digest := exitReportTestDigest()

	console := writeExitVerificationFixture(
		t,
		exitVerificationDocument(
			"1", "0", hex.EncodeToString(digest[:]),
		),
	)

	if err := Verify(console, digest); err != nil {
		t.Fatal(err)
	}

	changed := digest
	changed[0] ^= 0xff

	content := exitVerificationDocument(
		"1", "0", hex.EncodeToString(changed[:]),
	)

	if err := os.WriteFile(
		console+".exit.json",
		[]byte(content),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	if err := Verify(console, digest); !errors.Is(
		err, ErrConsoleDigestMismatch,
	) {
		t.Fatalf("previous verification incorrectly reused: %v", err)
	}

	if err := Verify(console, changed); err != nil {
		t.Fatalf("fresh matching observation rejected: %v", err)
	}
}
