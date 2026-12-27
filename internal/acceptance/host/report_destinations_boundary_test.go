package host

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func hostReportDestinationFixture(
	t *testing.T,
) evidenceDestinations {
	t.Helper()

	directory := t.TempDir()

	return evidenceDestinations{
		workingDirectory: directory,
		consolePath:      filepath.Join(directory, "console.jsonl"),
		filePath:         filepath.Join(directory, "file.jsonl"),
	}
}

func TestHostReportDestinationValidationPhases(t *testing.T) {
	destinations := hostReportDestinationFixture(t)
	directory := destinations.workingDirectory

	if err := validateHostReportDestinations(
		destinations,
		true,
	); err != nil {
		t.Fatalf("fresh preflight report destinations rejected: %v", err)
	}

	assertHostReportTestEntries(t, directory, 0)

	regressionPath := filepath.Join(
		directory,
		hostRegressionReportFilename,
	)

	// #nosec G703 -- Simulates regression publication in the test-owned directory.
	if err := os.WriteFile(
		regressionPath,
		[]byte(expectedHostRegressionTAP),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	if err := validateHostReportDestinations(
		destinations,
		true,
	); !errors.Is(err, errEvidenceDestinationExists) {
		t.Fatalf("existing regression preflight error = %v", err)
	}

	if err := validateHostReportDestinations(
		destinations,
		false,
	); err != nil {
		t.Fatalf("published regression rejected before launch: %v", err)
	}

	acceptancePath := filepath.Join(
		directory,
		hostAcceptanceReportFilename,
	)

	// #nosec G703 -- Simulates a competing final report in the test-owned directory.
	if err := os.WriteFile(
		acceptancePath,
		[]byte(expectedHostAcceptanceTAP),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	if err := validateHostReportDestinations(
		destinations,
		false,
	); !errors.Is(err, errEvidenceDestinationExists) {
		t.Fatalf("existing acceptance launch error = %v", err)
	}

	assertHostReportTestContents(
		t,
		regressionPath,
		expectedHostRegressionTAP,
	)

	assertHostReportTestContents(
		t,
		acceptancePath,
		expectedHostAcceptanceTAP,
	)

	assertHostReportTestEntries(t, directory, 2)
}

func TestHostReportDestinationInvalidPaths(t *testing.T) {
	valid := hostReportDestinationFixture(t)

	tests := []struct {
		name   string
		mutate func(*evidenceDestinations)
		want   error
	}{
		{
			"relative working directory",
			func(d *evidenceDestinations) {
				d.workingDirectory = "relative"
			},
			errInvalidEvidenceWorkingDirectory,
		},
		{
			"invalid working directory",
			func(d *evidenceDestinations) {
				d.workingDirectory += "\x00"
			},
			errInvalidEvidenceWorkingDirectory,
		},
		{
			"relative console",
			func(d *evidenceDestinations) {
				d.consolePath = "console.jsonl"
			},
			errInvalidEvidenceDestination,
		},
		{
			"relative file",
			func(d *evidenceDestinations) {
				d.filePath = "file.jsonl"
			},
			errInvalidEvidenceDestination,
		},
		{
			"foreign console parent",
			func(d *evidenceDestinations) {
				d.consolePath = filepath.Join(
					d.workingDirectory,
					"foreign",
					"console.jsonl",
				)
			},
			errInvalidEvidenceDestination,
		},
		{
			"foreign file parent",
			func(d *evidenceDestinations) {
				d.filePath = filepath.Join(
					d.workingDirectory,
					"foreign",
					"file.jsonl",
				)
			},
			errInvalidEvidenceDestination,
		},
		{
			"invalid file path",
			func(d *evidenceDestinations) {
				d.filePath += "\x00"
			},
			errInvalidEvidenceDestination,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			destinations := valid
			test.mutate(&destinations)

			for _, fresh := range []bool{true, false} {
				if err := validateHostReportDestinations(
					destinations,
					fresh,
				); !errors.Is(err, test.want) {
					t.Fatalf("invalid report destination error = %v", err)
				}
			}
		})
	}

	assertHostReportTestEntries(t, valid.workingDirectory, 0)
}
