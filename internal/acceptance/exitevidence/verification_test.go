package exitevidence

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

func writeExitVerificationFixture(
	t *testing.T,
	content string,
) string {
	t.Helper()

	console := filepath.Join(t.TempDir(), "host-acceptance.log")

	if err := os.WriteFile(
		console+".exit.json",
		[]byte(content),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	return console
}

func exitVerificationDocument(
	version string,
	exitCode string,
	digest string,
) string {
	return fmt.Sprintf(
		`{"schemaVersion":%s,"exitCode":%s,"consoleSHA256":%q}`,
		version,
		exitCode,
		digest,
	)
}

func TestVerifyExitEvidenceNativePublication(t *testing.T) {
	console := filepath.Join(t.TempDir(), "host-acceptance.log")
	digest := exitReportTestDigest()

	if err := Publish(console, successfulExit(), digest); err != nil {
		t.Fatal(err)
	}

	if err := Verify(console, digest); err != nil {
		t.Fatalf("native exit report rejected: %v", err)
	}

	if _, err := os.Stat(console); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("verification unexpectedly accessed a console destination: %v", err)
	}
}

func TestVerifyExitEvidenceCompatibleFormats(t *testing.T) {
	digest := exitReportTestDigest()
	lower := hex.EncodeToString(digest[:])
	upper := strings.ToUpper(lower)

	for _, tc := range []struct {
		name    string
		content string
	}{
		{
			"native",
			exitVerificationDocument("1", "0", lower) + "\n",
		},
		{
			"legacy PowerShell",
			exitVerificationDocument("1", "0", upper),
		},
		{
			"windows newline",
			exitVerificationDocument("1", "0", upper) + "\r\n",
		},
		{
			"reordered fields",
			fmt.Sprintf(
				`{"consoleSHA256":%q,"exitCode":0,"schemaVersion":1}`,
				lower,
			),
		},
		{
			"formatted object",
			fmt.Sprintf(
				"{\n  \"schemaVersion\": 1,\n  \"exitCode\": 0,\n  \"consoleSHA256\": %q\n}",
				lower,
			),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			console := writeExitVerificationFixture(t, tc.content)

			if err := Verify(console, digest); err != nil {
				t.Fatalf("valid exit evidence rejected: %v", err)
			}
		})
	}
}

func TestVerifyExitEvidenceInvalidSchema(t *testing.T) {
	digest := exitReportTestDigest()
	hash := hex.EncodeToString(digest[:])

	for _, content := range []string{
		`{}`,
		`{"schemaVersion":1,"exitCode":0}`,
		fmt.Sprintf(`{"exitCode":0,"consoleSHA256":%q}`, hash),
		fmt.Sprintf(`{"schemaVersion":1,"consoleSHA256":%q}`, hash),
		exitVerificationDocument("0", "0", hash),
		exitVerificationDocument("2", "0", hash),
		exitVerificationDocument(`"1"`, "0", hash),
		exitVerificationDocument("1.0", "0", hash),
		exitVerificationDocument("null", "0", hash),
		exitVerificationDocument("1", `"0"`, hash),
		exitVerificationDocument("1", "0.0", hash),
		exitVerificationDocument("1", "false", hash),
		exitVerificationDocument("1", "null", hash),
		fmt.Sprintf(
			`{"schemaVersion":1,"exitCode":0,"consoleSHA256":%q,"unexpected":true}`,
			hash,
		),
		fmt.Sprintf(
			`{"schemaVersion":1,"exitCode":0,"ConsoleSHA256":%q}`,
			hash,
		),
		`{"schemaVersion":1,"exitCode":0,"consoleSHA256":null}`,
	} {
		t.Run(content, func(t *testing.T) {
			console := writeExitVerificationFixture(t, content)

			if err := Verify(console, digest); !errors.Is(err, ErrInvalidExitReport) {
				t.Fatalf("invalid schema error = %v", err)
			}
		})
	}
}

func TestVerifyExitEvidenceUnsuccessfulExit(t *testing.T) {
	digest := exitReportTestDigest()
	hash := hex.EncodeToString(digest[:])

	for _, code := range []string{"1", "42", "255", "2147483647"} {
		t.Run(code, func(t *testing.T) {
			console := writeExitVerificationFixture(
				t,
				exitVerificationDocument("1", code, hash),
			)

			if err := Verify(console, digest); !errors.Is(err, ErrInvalidExitResult) {
				t.Fatalf("unsuccessful exit accepted: %v", err)
			}
		})
	}
}

func TestVerifyExitEvidenceInvalidDigest(t *testing.T) {
	digest := exitReportTestDigest()
	hash := hex.EncodeToString(digest[:])

	for _, invalid := range []string{
		"",
		hash[:63],
		hash + "0",
		"0x" + hash,
		" " + hash,
		hash + " ",
		strings.Repeat("z", 64),
	} {
		t.Run(invalid, func(t *testing.T) {
			console := writeExitVerificationFixture(
				t,
				exitVerificationDocument("1", "0", invalid),
			)

			if err := Verify(console, digest); !errors.Is(err, ErrInvalidExitReport) {
				t.Fatalf("invalid digest accepted: %v", err)
			}
		})
	}
}

func TestVerifyExitEvidenceDigestMismatch(t *testing.T) {
	digest := exitReportTestDigest()
	foreign := digest
	foreign[31] ^= 0xff

	console := writeExitVerificationFixture(
		t,
		exitVerificationDocument(
			"1",
			"0",
			hex.EncodeToString(foreign[:]),
		),
	)

	if err := Verify(console, digest); !errors.Is(err, ErrConsoleDigestMismatch) {
		t.Fatalf("foreign digest accepted: %v", err)
	}
}

func TestVerifyExitEvidenceInvalidAcquisition(t *testing.T) {
	digest := exitReportTestDigest()

	tests := []struct {
		name    string
		console string
		want    error
	}{
		{
			"relative console",
			"host.log",
			ErrInvalidReportDestination,
		},
		{
			"missing report",
			filepath.Join(t.TempDir(), "host.log"),
			evidence.ErrEvidenceUnavailable,
		},
		{
			"empty report",
			writeExitVerificationFixture(t, ""),
			evidence.ErrEmptyFinalSnapshot,
		},
		{
			"invalid JSON",
			writeExitVerificationFixture(t, `{"schemaVersion":1`),
			evidence.ErrInvalidRecord,
		},
		{
			"duplicate field",
			writeExitVerificationFixture(t, `{"exitCode":0,"exitCode":1}`),
			evidence.ErrInvalidRecord,
		},
		{
			"multiple documents",
			writeExitVerificationFixture(t, "{}\n{}"),
			evidence.ErrInvalidRecord,
		},
		{
			"oversized report",
			writeExitVerificationFixture(t, strings.Repeat(" ", 4097)),
			evidence.ErrInvalidSnapshotSize,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := Verify(tc.console, digest); !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}
