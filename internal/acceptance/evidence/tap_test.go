package evidence

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeTAPTestFixture(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "acceptance.tap")

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestReadTAPValid(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{
			"trailing plan",
			"TAP version 13\nok 1 - First check\nok 2 - Second check\n1..2\n",
		},
		{
			"leading plan",
			"TAP version 13\n1..2\nok 1 - First check\nok 2 - Second check\n",
		},
		{
			"windows report",
			"TAP version 13\r\nok 1 - First check\r\nok 2 - Second check\r\n1..2\r\n",
		},
	}

	expected := []TAPCheck{
		{Description: "First check"},
		{Description: "Second check"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, err := ReadTAP(writeTAPTestFixture(t, tc.content))

			if err != nil ||
				!slices.Equal(report.Checks, expected) ||
				len(report.Comments) != 0 {
				t.Fatalf("valid TAP report rejected: %+v, %v", report, err)
			}
		})
	}
}

func TestReadTAPSkippedChecks(t *testing.T) {
	content := "TAP version 13\n" +
		"ok 1 - Required connectivity\n" +
		"ok 2 - Optional external test # SKIP\n" +
		"ok 3 - Optional discovery # SKIP Not configured\n" +
		"1..3\n"

	expected := []TAPCheck{
		{Description: "Required connectivity"},
		{
			Description: "Optional external test",
			Skipped:     true,
		},
		{
			Description: "Optional discovery",
			Skipped:     true,
			SkipReason:  "Not configured",
		},
	}

	report, err := ReadTAP(writeTAPTestFixture(t, content))

	if err != nil || !slices.Equal(report.Checks, expected) {
		t.Fatalf("skip information lost: %+v, %v", report, err)
	}
}

func TestReadTAPRecoveryComments(t *testing.T) {
	content := "TAP version 13\n" +
		"1..3\n" +
		"ok 1 - Initial gateway connectivity\n" +
		"ok 2 - Transport interruption\n" +
		"ok 3 - Gateway recovery\n" +
		"# Recovery observation: 12 seconds\n"

	report, err := ReadTAP(writeTAPTestFixture(t, content))

	if err != nil ||
		len(report.Checks) != 3 ||
		!slices.Equal(
			report.Comments,
			[]string{"Recovery observation: 12 seconds"},
		) {
		t.Fatalf("recovery comment lost: %+v, %v", report, err)
	}
}

func TestReadTAPInvalid(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
	}{
		{
			"missing version",
			"ok 1 - Check\n1..1\n",
		},
		{
			"unsupported version",
			"TAP version 12\nok 1 - Check\n1..1\n",
		},
		{
			"duplicate version",
			"TAP version 13\nTAP version 13\nok 1 - Check\n1..1\n",
		},
		{
			"missing plan",
			"TAP version 13\nok 1 - Check\n",
		},
		{
			"duplicate plan",
			"TAP version 13\n1..1\nok 1 - Check\n1..1\n",
		},
		{
			"empty plan",
			"TAP version 13\n1..0\n",
		},
		{
			"global skip",
			"TAP version 13\n1..0 # SKIP\n",
		},
		{
			"missing check",
			"TAP version 13\nok 1 - Check\n1..2\n",
		},
		{
			"additional check",
			"TAP version 13\n1..1\nok 1 - Check\nok 2 - Extra\n",
		},
		{
			"middle plan",
			"TAP version 13\nok 1 - Check\n1..2\nok 2 - Other\n",
		},
		{
			"repeated check number",
			"TAP version 13\nok 1 - First\nok 1 - Second\n1..2\n",
		},
		{
			"out of order check",
			"TAP version 13\nok 2 - Second\nok 1 - First\n1..2\n",
		},
		{
			"failed check",
			"TAP version 13\nnot ok 1 - Check\n1..1\n",
		},
		{
			"failed skipped check",
			"TAP version 13\nnot ok 1 - Check # SKIP\n1..1\n",
		},
		{
			"todo check",
			"TAP version 13\nok 1 - Check # TODO\n1..1\n",
		},
		{
			"malformed directive",
			"TAP version 13\nok 1 - Check # SKIPPED\n1..1\n",
		},
		{
			"missing description",
			"TAP version 13\nok 1 - \n1..1\n",
		},
		{
			"noncanonical number",
			"TAP version 13\nok 01 - Check\n1..1\n",
		},
		{
			"noncanonical plan",
			"TAP version 13\nok 1 - Check\n1..01\n",
		},
		{
			"excessive plan",
			"TAP version 13\n1..129\nok 1 - Check\n",
		},
		{
			"bail out",
			"TAP version 13\nok 1 - Check\nBail out!\n1..1\n",
		},
		{
			"unexpected output",
			"TAP version 13\nok 1 - Check\n1..1\nunexpected\n",
		},
		{
			"control character",
			"TAP version 13\nok 1 - Check\x00\n1..1\n",
		},
		{
			"empty line",
			"TAP version 13\n\nok 1 - Check\n1..1\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := ReadTAP(writeTAPTestFixture(t, tc.content))

			if !errors.Is(err, ErrInvalidTAPReport) ||
				len(report.Checks) != 0 ||
				len(report.Comments) != 0 {
				t.Fatalf("invalid TAP report accepted: %+v, %v", report, err)
			}
		})
	}
}

func TestReadTAPInvalidAcquisition(t *testing.T) {
	tests := []struct {
		name string
		path string
		want error
	}{
		{
			"relative path",
			"acceptance.tap",
			ErrInvalidEvidencePath,
		},
		{
			"missing report",
			filepath.Join(t.TempDir(), "missing.tap"),
			ErrEvidenceUnavailable,
		},
		{
			"directory",
			t.TempDir(),
			ErrEvidenceUnavailable,
		},
		{
			"empty report",
			writeTAPTestFixture(t, ""),
			ErrEmptyFinalSnapshot,
		},
		{
			"incomplete report",
			writeTAPTestFixture(t, "TAP version 13\nok 1 - Check\n1..1"),
			ErrIncompleteFinalSnapshot,
		},
		{
			"oversized report",
			writeTAPTestFixture(t, strings.Repeat("x", 65536)+"\n"),
			ErrInvalidSnapshotSize,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, err := ReadTAP(tc.path)

			if !errors.Is(err, tc.want) ||
				len(report.Checks) != 0 ||
				len(report.Comments) != 0 {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}
