package verify

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

const verifyTestHostRegressionTAP = `TAP version 13
ok 1 - Hypervisor present
ok 2 - Hyper-V Virtual Machine Management running
ok 3 - Host binary integrity
ok 4 - Test binary integrity
ok 5 - Gateway test binary integrity
ok 6 - Dependency diagnostic test binary integrity
ok 7 - Windows regression suite
ok 8 - Windows gateway regression suite
ok 9 - Windows dependency diagnostic regression suite
ok 10 - Structured runtime evidence not requested # SKIP
1..10
`

const verifyTestHostAcceptanceTAP = `TAP version 13
ok 1 - Hypervisor present
ok 2 - Hyper-V Virtual Machine Management running
ok 3 - Host binary integrity
ok 4 - Test binary integrity
ok 5 - Gateway test binary integrity
ok 6 - Dependency diagnostic test binary integrity
ok 7 - Windows regression explicitly skipped # SKIP
ok 8 - Windows gateway regression explicitly skipped # SKIP
ok 9 - Windows dependency regression explicitly skipped # SKIP
ok 10 - Console and file structured JSON evidence
ok 11 - Console runtime lifecycle and recovery
ok 12 - File runtime lifecycle and recovery
ok 13 - Console TCP UDP policy and metric evidence
ok 14 - File TCP UDP policy and metric evidence
ok 15 - Matching critical logging sink evidence
ok 16 - Successful host process exit
1..16
`

const verifyTestGuestConnectivityTAP = `TAP version 13
ok 1 - Guest interface exists
ok 2 - Expected guest IPv4 address
ok 3 - Default route through gateway
ok 4 - Local HTTP service
ok 5 - Local DNS over UDP
ok 6 - Local DNS over TCP
ok 7 - Default system resolver
ok 8 - Host DNS over UDP
ok 9 - Host DNS over TCP
ok 10 - Host DNS through system resolver
ok 11 - External TCP: no authorized endpoint configured # SKIP
ok 12 - Negative TCP policy: no test endpoint configured # SKIP
1..12
`

const verifyTestGuestRecoveryTAP = `TAP version 13
1..3
ok 1 - Initial gateway connectivity
ok 2 - Transport interruption
ok 3 - Gateway recovery
# Recovery observation: 12 seconds
`

func writeVerifyTAPFixture(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "acceptance.tap")

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestVerifyTAPEvidenceValid(t *testing.T) {
	tests := []struct {
		name    string
		kind    acceptanceTAPKind
		content string
		want    time.Duration
	}{
		{
			"host regression",
			tapHostRegression,
			verifyTestHostRegressionTAP,
			0,
		},
		{
			"host acceptance",
			tapHostAcceptance,
			verifyTestHostAcceptanceTAP,
			0,
		},
		{
			"guest connectivity",
			tapGuestConnectivity,
			verifyTestGuestConnectivityTAP,
			0,
		},
		{
			"guest recovery",
			tapGuestRecovery,
			verifyTestGuestRecoveryTAP,
			12 * time.Second,
		},
		{
			"windows host report",
			tapHostAcceptance,
			strings.ReplaceAll(verifyTestHostAcceptanceTAP, "\n", "\r\n"),
			0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := writeVerifyTAPFixture(t, tc.content)

			duration, err := verifyTAPEvidence(path, tc.kind)

			if err != nil || duration != tc.want {
				t.Fatalf("verification = %v, %v; want %v", duration, err, tc.want)
			}
		})
	}
}

func TestVerifyTAPEvidenceRequiredChecks(t *testing.T) {
	tests := []struct {
		name    string
		kind    acceptanceTAPKind
		content string
	}{
		{
			"host regression skipped",
			tapHostRegression,
			strings.Replace(
				verifyTestHostRegressionTAP,
				"ok 7 - Windows regression suite",
				"ok 7 - Windows regression suite # SKIP",
				1,
			),
		},
		{
			"host exit skipped",
			tapHostAcceptance,
			strings.Replace(
				verifyTestHostAcceptanceTAP,
				"Successful host process exit\n",
				"Successful host process exit # SKIP\n",
				1,
			),
		},
		{
			"guest DNS skipped",
			tapGuestConnectivity,
			strings.Replace(
				verifyTestGuestConnectivityTAP,
				"Host DNS over UDP\n",
				"Host DNS over UDP # SKIP\n",
				1,
			),
		},
		{
			"substituted mandatory check",
			tapHostAcceptance,
			strings.Replace(
				verifyTestHostAcceptanceTAP,
				"Successful host process exit",
				"Unrelated successful operation",
				1,
			),
		},
		{
			"duplicate description",
			tapGuestConnectivity,
			strings.Replace(
				verifyTestGuestConnectivityTAP,
				"Local DNS over TCP",
				"Local DNS over UDP",
				1,
			),
		},
		{
			"missing check with adjusted plan",
			tapGuestConnectivity,
			strings.Replace(
				verifyTestGuestConnectivityTAP,
				"ok 12 - Negative TCP policy: no test endpoint configured # SKIP\n1..12",
				"1..11",
				1,
			),
		},
		{
			"unexpected successful optional check",
			tapGuestConnectivity,
			strings.Replace(
				verifyTestGuestConnectivityTAP,
				"External TCP: no authorized endpoint configured # SKIP",
				"External TCP: no authorized endpoint configured",
				1,
			),
		},
		{
			"foreign skip reason",
			tapHostAcceptance,
			strings.Replace(
				verifyTestHostAcceptanceTAP,
				"Windows regression explicitly skipped # SKIP",
				"Windows regression explicitly skipped # SKIP Test failed",
				1,
			),
		},
		{
			"unexpected comment",
			tapHostRegression,
			verifyTestHostRegressionTAP + "# Unrelated observation\n",
		},
		{
			"wrong report role",
			tapHostAcceptance,
			verifyTestHostRegressionTAP,
		},
		{
			"recovery interruption skipped",
			tapGuestRecovery,
			strings.Replace(
				verifyTestGuestRecoveryTAP,
				"Transport interruption\n",
				"Transport interruption # SKIP\n",
				1,
			),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := writeVerifyTAPFixture(t, tc.content)

			duration, err := verifyTAPEvidence(path, tc.kind)

			if !errors.Is(err, errInvalidAcceptanceTAP) || duration != 0 {
				t.Fatalf("invalid acceptance contract accepted: %v, %v", duration, err)
			}
		})
	}
}

func TestVerifyTAPEvidenceRecoveryBoundaries(t *testing.T) {
	tests := []struct {
		comment string
		want    time.Duration
		valid   bool
	}{
		{"# Recovery observation: 0 seconds\n", 0, true},
		{"# Recovery observation: 119 seconds\n", 119 * time.Second, true},
		{"# Recovery observation: 120 seconds\n", 0, false},
		{"# Recovery observation: 121 seconds\n", 0, false},
		{"# Recovery observation: -1 seconds\n", 0, false},
		{"# Recovery observation: 01 seconds\n", 0, false},
		{"# Recovery observation: 1.5 seconds\n", 0, false},
		{"# Recovery observation: 12 milliseconds\n", 0, false},
		{"# Recovery observation: 18446744073709551616 seconds\n", 0, false},
		{"# Recovery observation: 12 seconds\n# Recovery observation: 12 seconds\n", 0, false},
		{"# Unrelated observation\n", 0, false},
		{"", 0, false},
	}

	for _, tc := range tests {
		t.Run(tc.comment, func(t *testing.T) {
			content := strings.Replace(
				verifyTestGuestRecoveryTAP,
				"# Recovery observation: 12 seconds\n",
				tc.comment,
				1,
			)

			path := writeVerifyTAPFixture(t, content)

			duration, err := verifyTAPEvidence(path, tapGuestRecovery)

			if tc.valid {
				if err != nil || duration != tc.want {
					t.Fatalf("valid recovery duration rejected: %v, %v", duration, err)
				}
			} else if !errors.Is(err, errInvalidAcceptanceTAP) || duration != 0 {
				t.Fatalf("invalid recovery duration accepted: %v, %v", duration, err)
			}
		})
	}
}

func TestVerifyTAPEvidenceInvalidKind(t *testing.T) {
	path := writeVerifyTAPFixture(t, verifyTestHostRegressionTAP)

	for _, kind := range []acceptanceTAPKind{0, 5, 255} {
		duration, err := verifyTAPEvidence(path, kind)

		if !errors.Is(err, errInvalidAcceptanceTAP) || duration != 0 {
			t.Fatalf("invalid TAP role accepted: %v, %v", duration, err)
		}
	}
}

func TestVerifyTAPEvidenceAcquisitionFailure(t *testing.T) {
	tests := []struct {
		path string
		want error
	}{
		{
			filepath.Join(t.TempDir(), "missing.tap"),
			evidence.ErrEvidenceUnavailable,
		},
		{
			writeVerifyTAPFixture(t, ""),
			evidence.ErrEmptyFinalSnapshot,
		},
		{
			writeVerifyTAPFixture(t, "TAP version 13\nnot ok 1 - Check\n1..1\n"),
			evidence.ErrInvalidTAPReport,
		},
		{
			writeVerifyTAPFixture(t, "TAP version 13\nok 1 - Check\n1..1"),
			evidence.ErrIncompleteFinalSnapshot,
		},
	}

	for _, tc := range tests {
		duration, err := verifyTAPEvidence(tc.path, tapHostRegression)

		if !errors.Is(err, tc.want) || duration != 0 {
			t.Fatalf("verification error = %v, want %v", err, tc.want)
		}
	}
}
