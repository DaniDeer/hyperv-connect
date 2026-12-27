package host

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/reportfile"
)

const expectedHostRegressionTAP = `TAP version 13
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

const expectedHostAcceptanceTAP = `TAP version 13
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

func hostReportTestQualification() hostReportQualification {
	return hostReportQualification{
		preflightVerified: true,
		artifactsVerified: true,
		regressions: hostRegressionResult{
			completed: [3]bool{true, true, true},
		},
		regressionReportPublished: true,
		shutdownCompleted:         true,
	}
}

func assertHostReportTestContents(
	t *testing.T,
	path string,
	expected string,
) {
	t.Helper()

	// #nosec G304 -- Reads a fixed report in a test-owned directory.
	actual, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if string(actual) != expected {
		t.Fatalf("report contents = %q, want %q", actual, expected)
	}
}

func assertHostReportTestEntries(
	t *testing.T,
	directory string,
	expected int,
) {
	t.Helper()

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != expected {
		t.Fatalf("directory entries = %d, want %d", len(entries), expected)
	}
}

func TestHostTAPReportFilenameContract(t *testing.T) {
	if hostRegressionReportFilename != "host-regression.tap" ||
		hostAcceptanceReportFilename != "host-acceptance.tap" {
		t.Fatal("unexpected report filenames")
	}
}

func TestHostTAPReportRendering(t *testing.T) {
	qualified := hostReportTestQualification()

	regressionQualified := qualified
	regressionQualified.regressionReportPublished = false
	regressionQualified.shutdownCompleted = false

	tests := []struct {
		name      string
		qualified hostReportQualification
		render    func(hostReportQualification) ([]byte, error)
		expected  string
	}{
		{
			"regression",
			regressionQualified,
			renderHostRegressionReport,
			expectedHostRegressionTAP,
		},
		{
			"acceptance",
			qualified,
			renderHostAcceptanceReport,
			expectedHostAcceptanceTAP,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actual, err := test.render(test.qualified)
			if err != nil {
				t.Fatalf("report rendering failed: %v", err)
			}

			if string(actual) != test.expected {
				t.Fatalf(
					"report = %q, want %q",
					actual,
					test.expected,
				)
			}
		})
	}
}

func TestHostTAPReportIncompleteQualification(t *testing.T) {
	tests := []struct {
		name            string
		mutate          func(*hostReportQualification)
		regressionValid bool
	}{
		{
			"zero value",
			func(q *hostReportQualification) {
				*q = hostReportQualification{}
			},
			false,
		},
		{
			"preflight missing",
			func(q *hostReportQualification) {
				q.preflightVerified = false
			},
			false,
		},
		{
			"artifact verification missing",
			func(q *hostReportQualification) {
				q.artifactsVerified = false
			},
			false,
		},
		{
			"host regression missing",
			func(q *hostReportQualification) {
				q.regressions.completed[0] = false
			},
			false,
		},
		{
			"gateway regression missing",
			func(q *hostReportQualification) {
				q.regressions.completed[1] = false
			},
			false,
		},
		{
			"dependency regression missing",
			func(q *hostReportQualification) {
				q.regressions.completed[2] = false
			},
			false,
		},
		{
			"regression report not published",
			func(q *hostReportQualification) {
				q.regressionReportPublished = false
			},
			true,
		},
		{
			"shutdown not completed",
			func(q *hostReportQualification) {
				q.shutdownCompleted = false
			},
			true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			qualified := hostReportTestQualification()
			test.mutate(&qualified)

			directory := t.TempDir()

			if !test.regressionValid {
				contents, err := renderHostRegressionReport(qualified)

				if !errors.Is(err, errHostReportIncomplete) ||
					len(contents) != 0 {
					t.Fatal("incomplete regression evidence accepted")
				}

				if err := publishHostRegressionReport(
					directory,
					qualified,
				); !errors.Is(err, errHostReportIncomplete) {
					t.Fatalf("incomplete regression publication: %v", err)
				}
			}

			contents, err := renderHostAcceptanceReport(qualified)

			if !errors.Is(err, errHostReportIncomplete) ||
				len(contents) != 0 {
				t.Fatal("incomplete final acceptance evidence accepted")
			}

			if err := publishHostAcceptanceReport(
				directory,
				qualified,
			); !errors.Is(err, errHostReportIncomplete) {
				t.Fatalf("incomplete acceptance publication: %v", err)
			}

			assertHostReportTestEntries(t, directory, 0)
		})
	}
}

func TestHostTAPReportPublication(t *testing.T) {
	directory := t.TempDir()
	qualified := hostReportTestQualification()

	qualified.regressionReportPublished = false
	qualified.shutdownCompleted = false

	if err := publishHostRegressionReport(
		directory,
		qualified,
	); err != nil {
		t.Fatalf("regression report publication failed: %v", err)
	}

	assertHostReportTestContents(
		t,
		filepath.Join(directory, "host-regression.tap"),
		expectedHostRegressionTAP,
	)

	assertHostReportTestEntries(t, directory, 1)

	qualified.regressionReportPublished = true
	qualified.shutdownCompleted = true

	if err := publishHostAcceptanceReport(
		directory,
		qualified,
	); err != nil {
		t.Fatalf("acceptance report publication failed: %v", err)
	}

	assertHostReportTestContents(
		t,
		filepath.Join(directory, "host-acceptance.tap"),
		expectedHostAcceptanceTAP,
	)

	assertHostReportTestContents(
		t,
		filepath.Join(directory, "host-regression.tap"),
		expectedHostRegressionTAP,
	)

	assertHostReportTestEntries(t, directory, 2)
}

func TestHostTAPReportNoClobber(t *testing.T) {
	qualified := hostReportTestQualification()

	tests := []struct {
		filename string
		publish  func(string, hostReportQualification) error
	}{
		{
			"host-regression.tap",
			publishHostRegressionReport,
		},
		{
			"host-acceptance.tap",
			publishHostAcceptanceReport,
		},
	}

	for _, test := range tests {
		t.Run(test.filename, func(t *testing.T) {
			directory := t.TempDir()
			path := filepath.Join(directory, test.filename)

			original := "independent existing report\n"

			// #nosec G703 -- Creates a fixed fixture in a test-owned directory.
			if err := os.WriteFile(
				path,
				[]byte(original),
				0o600,
			); err != nil {
				t.Fatal(err)
			}

			if err := test.publish(
				directory,
				qualified,
			); !errors.Is(err, reportfile.ErrExists) {
				t.Fatalf("existing report publication error = %v", err)
			}

			assertHostReportTestContents(t, path, original)
			assertHostReportTestEntries(t, directory, 1)
		})
	}
}

func TestHostTAPReportInvalidDirectory(t *testing.T) {
	directory := t.TempDir()
	qualified := hostReportTestQualification()

	for _, path := range []string{
		"",
		"relative",
		directory + string(os.PathSeparator) + ".",
		directory + "\x00",
	} {
		if err := publishHostRegressionReport(
			path,
			qualified,
		); !errors.Is(err, errInvalidEvidenceWorkingDirectory) {
			t.Errorf("invalid regression report directory %q: %v", path, err)
		}

		if err := publishHostAcceptanceReport(
			path,
			qualified,
		); !errors.Is(err, errInvalidEvidenceWorkingDirectory) {
			t.Errorf("invalid acceptance report directory %q: %v", path, err)
		}
	}

	assertHostReportTestEntries(t, directory, 0)
}

func TestHostTAPReportUnavailableParent(t *testing.T) {
	directory := t.TempDir()
	missing := filepath.Join(directory, "missing")
	qualified := hostReportTestQualification()

	if err := publishHostRegressionReport(
		missing,
		qualified,
	); !errors.Is(err, reportfile.ErrPublicationFailed) {
		t.Fatalf("unavailable regression report directory: %v", err)
	}

	if err := publishHostAcceptanceReport(
		missing,
		qualified,
	); !errors.Is(err, reportfile.ErrPublicationFailed) {
		t.Fatalf("unavailable acceptance report directory: %v", err)
	}

	assertHostReportTestEntries(t, directory, 0)
}
