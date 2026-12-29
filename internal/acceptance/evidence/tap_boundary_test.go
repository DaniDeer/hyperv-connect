package evidence

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestReadTAPBoundaryMaximumChecks(t *testing.T) {
	var content strings.Builder

	content.WriteString("TAP version 13\n")

	for i := 1; i <= 128; i++ {
		content.WriteString("ok " + strconv.Itoa(i) + " - Check\n")
	}

	valid := content.String() + "1..128\n"

	report, err := ReadTAP(writeTAPTestFixture(t, valid))

	if err != nil || len(report.Checks) != 128 {
		t.Fatalf("maximum-sized plan rejected: %v", err)
	}

	invalid := content.String() + "ok 129 - Excess check\n1..128\n"

	report, err = ReadTAP(writeTAPTestFixture(t, invalid))

	if !errors.Is(err, ErrInvalidTAPReport) ||
		len(report.Checks) != 0 ||
		len(report.Comments) != 0 {
		t.Fatalf("excessive check count accepted: %v", err)
	}
}

func TestReadTAPBoundaryMaximumReportBytes(t *testing.T) {
	content := "TAP version 13\nok 1 - Check\n1..1\n# "

	content += strings.Repeat("x", 65536-len(content)-1) + "\n"

	report, err := ReadTAP(writeTAPTestFixture(t, content))

	if err != nil ||
		len(report.Checks) != 1 ||
		len(report.Comments) != 1 {
		t.Fatalf("maximum-sized TAP report rejected: %v", err)
	}

	oversized := strings.TrimSuffix(content, "\n") + "x\n"

	report, err = ReadTAP(writeTAPTestFixture(t, oversized))

	if !errors.Is(err, ErrInvalidSnapshotSize) ||
		len(report.Checks) != 0 ||
		len(report.Comments) != 0 {
		t.Fatalf("oversized TAP report accepted: %v", err)
	}
}

func TestReadTAPBoundaryAmbiguousText(t *testing.T) {
	for _, line := range []string{
		"ok 1 - Check # SKIP ",
		"ok 1 - Check # SKIP  Reason",
		"ok 1 - Check # SKIP Reason # TODO",
		"ok 1 - Check # SKIP # SKIP",
		"ok 1 - Check # skip",
		"ok 1 - Check #unknown",
		"ok 1 -  Leading space",
		"ok 1 - Check\t",
		"ok 1 - Check\r\r",
		"ok 1 - Check\x7f",
		"ok 1 - Chéck",
		"#  Leading comment space",
		"# ",
		"ok 1 - Check\n# ",
		"ok 1 - Check\n1..18446744073709551616",
	} {
		t.Run(line, func(t *testing.T) {
			content := "TAP version 13\n" + line + "\n1..1\n"

			report, err := ReadTAP(
				writeTAPTestFixture(t, content),
			)

			if !errors.Is(err, ErrInvalidTAPReport) ||
				len(report.Checks) != 0 ||
				len(report.Comments) != 0 {
				t.Fatalf("ambiguous TAP content accepted: %v", err)
			}
		})
	}
}

func TestReadTAPBoundaryPlanParsing(t *testing.T) {
	for _, value := range []string{
		"2..1",
		"1..-1",
		"1..+1",
		"1..01",
		"1..",
		"1..129",
	} {
		count, err := parseTAPPlan(value)

		if !errors.Is(err, ErrInvalidTAPReport) ||
			count != 0 {
			t.Fatalf("invalid plan accepted: %q, %v", value, err)
		}
	}
}

func TestReadTAPBoundaryUnterminatedInternalReport(t *testing.T) {
	report, err := parseTAPReport(
		[]byte("TAP version 13\nok 1 - Check\n1..1"),
	)

	if !errors.Is(err, ErrInvalidTAPReport) ||
		len(report.Checks) != 0 ||
		len(report.Comments) != 0 {
		t.Fatalf("unterminated TAP document accepted: %v", err)
	}
}

func TestReadTAPBoundarySymbolicLink(t *testing.T) {
	path := writeTAPTestFixture(
		t,
		"TAP version 13\nok 1 - Check\n1..1\n",
	)

	link := filepath.Join(t.TempDir(), "linked.tap")

	if err := os.Symlink(path, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symbolic links unavailable: %v", err)
		}

		t.Fatal(err)
	}

	report, err := ReadTAP(link)

	if !errors.Is(err, ErrEvidenceUnavailable) ||
		len(report.Checks) != 0 ||
		len(report.Comments) != 0 {
		t.Fatalf("symbolic link accepted as TAP evidence: %v", err)
	}
}

func TestReadTAPBoundaryIndependentObservations(t *testing.T) {
	path := writeTAPTestFixture(
		t,
		"TAP version 13\nok 1 - Check\n1..1\n",
	)

	first, err := ReadTAP(path)
	if err != nil || len(first.Checks) != 1 {
		t.Fatalf("initial TAP observation failed: %v", err)
	}

	first.Checks[0].Description = "modified by caller"

	second, err := ReadTAP(path)
	if err != nil || len(second.Checks) != 1 ||
		second.Checks[0].Description != "Check" {
		t.Fatalf("independent TAP observation lost: %v", err)
	}

	if err := os.WriteFile(
		path,
		[]byte("TAP version 13\nnot ok 1 - Check\n1..1\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	third, err := ReadTAP(path)

	if !errors.Is(err, ErrInvalidTAPReport) ||
		len(third.Checks) != 0 ||
		len(third.Comments) != 0 {
		t.Fatalf("stale successful observation reused: %v", err)
	}
}
