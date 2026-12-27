package host

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/reportfile"
)

func TestHostTAPReportIndependentRendering(t *testing.T) {
	qualified := hostReportTestQualification()

	tests := []struct {
		name     string
		render   func(hostReportQualification) ([]byte, error)
		expected string
	}{
		{
			"regression",
			renderHostRegressionReport,
			expectedHostRegressionTAP,
		},
		{
			"acceptance",
			renderHostAcceptanceReport,
			expectedHostAcceptanceTAP,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			first, err := test.render(qualified)
			if err != nil {
				t.Fatal(err)
			}

			first[0] = 'X'

			second, err := test.render(qualified)
			if err != nil {
				t.Fatal(err)
			}

			if string(second) != test.expected {
				t.Fatal("previous rendering modified canonical report")
			}
		})
	}
}

func TestHostTAPReportRepeatedPublication(t *testing.T) {
	qualified := hostReportTestQualification()

	tests := []struct {
		filename string
		publish  func(string, hostReportQualification) error
		expected string
	}{
		{
			hostRegressionReportFilename,
			publishHostRegressionReport,
			expectedHostRegressionTAP,
		},
		{
			hostAcceptanceReportFilename,
			publishHostAcceptanceReport,
			expectedHostAcceptanceTAP,
		},
	}

	for _, test := range tests {
		t.Run(test.filename, func(t *testing.T) {
			directory := t.TempDir()

			if err := test.publish(directory, qualified); err != nil {
				t.Fatal(err)
			}

			if err := test.publish(
				directory,
				qualified,
			); !errors.Is(err, reportfile.ErrExists) {
				t.Fatalf("repeated report publication error = %v", err)
			}

			assertHostReportTestContents(
				t,
				filepath.Join(directory, test.filename),
				test.expected,
			)

			assertHostReportTestEntries(t, directory, 1)
		})
	}
}

func TestHostTAPReportIncompleteFinalPreservesRegression(t *testing.T) {
	directory := t.TempDir()
	qualified := hostReportTestQualification()

	qualified.regressionReportPublished = false
	qualified.shutdownCompleted = false

	if err := publishHostRegressionReport(
		directory,
		qualified,
	); err != nil {
		t.Fatal(err)
	}

	qualified.regressionReportPublished = true

	if err := publishHostAcceptanceReport(
		directory,
		qualified,
	); !errors.Is(err, errHostReportIncomplete) {
		t.Fatalf("premature final report publication error = %v", err)
	}

	assertHostReportTestContents(
		t,
		filepath.Join(directory, hostRegressionReportFilename),
		expectedHostRegressionTAP,
	)

	assertHostReportTestEntries(t, directory, 1)
}
