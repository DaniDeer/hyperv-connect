package host

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

func TestHostReportDestinationFreshPreflight(t *testing.T) {
	directory := t.TempDir()
	settings := evidenceHostProfile(t, directory)

	destinations, err := prepareEvidenceDestinations(
		settings,
		evidenceLoggingSettings(t, acceptanceTelemetryConfig()),
	)

	if err != nil {
		t.Fatalf("fresh report destinations rejected: %v", err)
	}

	if destinations.workingDirectory != directory {
		t.Fatal("incorrect qualified working directory")
	}

	assertHostReportTestEntries(t, directory, 0)
}

func TestHostReportDestinationExistingFile(t *testing.T) {
	for _, filename := range []string{
		"host-regression.tap",
		"host-acceptance.tap",
	} {
		t.Run(filename, func(t *testing.T) {
			directory := t.TempDir()
			settings := evidenceHostProfile(t, directory)

			path := filepath.Join(directory, filename)
			original := "existing independent report\n"

			// #nosec G703 -- Creates a fixed report fixture in a test-owned directory.
			if err := os.WriteFile(
				path,
				[]byte(original),
				0o600,
			); err != nil {
				t.Fatal(err)
			}

			destinations, err := prepareEvidenceDestinations(
				settings,
				evidenceLoggingSettings(t, acceptanceTelemetryConfig()),
			)

			if !errors.Is(err, errEvidenceDestinationExists) {
				t.Errorf("existing report preflight error = %v", err)
			}

			if destinations != (evidenceDestinations{}) {
				t.Error("existing report permitted preflight qualification")
			}

			assertHostReportTestContents(t, path, original)
			assertHostReportTestEntries(t, directory, 1)
		})
	}
}

func TestHostReportDestinationExistingDirectory(t *testing.T) {
	for _, filename := range []string{
		"host-regression.tap",
		"host-acceptance.tap",
	} {
		t.Run(filename, func(t *testing.T) {
			directory := t.TempDir()
			settings := evidenceHostProfile(t, directory)

			path := filepath.Join(directory, filename)

			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}

			destinations, err := prepareEvidenceDestinations(
				settings,
				evidenceLoggingSettings(t, acceptanceTelemetryConfig()),
			)

			if !errors.Is(err, errEvidenceDestinationExists) {
				t.Errorf("existing report directory error = %v", err)
			}

			if destinations != (evidenceDestinations{}) {
				t.Error("report directory permitted preflight qualification")
			}

			info, err := os.Stat(path)
			if err != nil || !info.IsDir() {
				t.Fatal("existing report directory was modified")
			}

			assertHostReportTestEntries(t, directory, 1)
		})
	}
}

func TestHostReportDestinationExistingSymbolicLink(t *testing.T) {
	for _, filename := range []string{
		"host-regression.tap",
		"host-acceptance.tap",
	} {
		t.Run(filename, func(t *testing.T) {
			directory := t.TempDir()
			settings := evidenceHostProfile(t, directory)

			path := filepath.Join(directory, filename)
			target := filepath.Join(directory, "missing-report-target")

			if err := os.Symlink(target, path); err != nil {
				if runtime.GOOS == "windows" {
					t.Skipf("symbolic link creation unavailable: %v", err)
				}

				t.Fatal(err)
			}

			destinations, err := prepareEvidenceDestinations(
				settings,
				evidenceLoggingSettings(t, acceptanceTelemetryConfig()),
			)

			if !errors.Is(err, errEvidenceDestinationExists) {
				t.Errorf("existing report symbolic link error = %v", err)
			}

			if destinations != (evidenceDestinations{}) {
				t.Error("report symbolic link permitted preflight qualification")
			}

			info, err := os.Lstat(path)
			if err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Fatal("existing report symbolic link was modified")
			}

			if _, err := os.Lstat(target); !errors.Is(
				err,
				os.ErrNotExist,
			) {
				t.Fatal("symbolic link target was unexpectedly created")
			}

			assertHostReportTestEntries(t, directory, 1)
		})
	}
}

func TestHostReportDestinationCollision(t *testing.T) {
	for _, report := range []string{
		"host-regression.tap",
		"host-acceptance.tap",
	} {
		for _, filename := range []string{
			report,
			strings.ToUpper(report),
		} {
			for _, target := range []string{"console", "file"} {
				t.Run(filename+"/"+target, func(t *testing.T) {
					directory := t.TempDir()
					settings := evidenceHostProfile(t, directory)
					declared := acceptanceTelemetryConfig()

					switch target {
					case "console":
						settings.Evidence.ConsoleLog = filename

					case "file":
						settings.Evidence.FileLog = filename
						declared.Logging.File.Path = filename
					}

					destinations, err := prepareEvidenceDestinations(
						settings,
						evidenceLoggingSettings(t, declared),
					)

					if !errors.Is(err, errEvidenceDestinationCollision) {
						t.Errorf("report destination collision error = %v", err)
					}

					if destinations != (evidenceDestinations{}) {
						t.Error("report collision permitted preflight qualification")
					}

					assertHostReportTestEntries(t, directory, 0)
				})
			}
		}
	}
}

func TestHostReportDestinationLaunchRevalidation(t *testing.T) {
	preflight, directory, _ := configurationRevalidationFixture(t)

	regressionPath := filepath.Join(directory, "host-regression.tap")
	acceptancePath := filepath.Join(directory, "host-acceptance.tap")

	regression := expectedHostRegressionTAP
	existing := "independent existing acceptance report\n"

	// #nosec G703 -- Simulates the already published regression report in the test-owned directory.
	if err := os.WriteFile(
		regressionPath,
		[]byte(regression),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	// #nosec G703 -- Simulates a competing acceptance report after preflight.
	if err := os.WriteFile(
		acceptancePath,
		[]byte(existing),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	calls := 0

	owned, err := startHostConnectorWith(
		preflight,
		directory,
		func(string) error {
			return nil
		},
		func(process.Spec) (*process.Process, error) {
			calls++

			return nil, process.ErrStartFailed
		},
	)

	if !errors.Is(err, errEvidenceDestinationExists) {
		t.Errorf("existing acceptance report launch error = %v", err)
	}

	if owned != nil || calls != 0 {
		t.Error("existing acceptance report permitted process acquisition")
	}

	if _, err := os.Lstat(
		preflight.evidence.consolePath,
	); !errors.Is(err, os.ErrNotExist) {
		t.Error("existing acceptance report permitted console acquisition")
	}

	assertHostReportTestContents(t, regressionPath, regression)
	assertHostReportTestContents(t, acceptancePath, existing)
}

func TestHostReportDestinationLaunchAllowsRegressionReport(t *testing.T) {
	preflight, directory, _ := configurationRevalidationFixture(t)

	path := filepath.Join(directory, "host-regression.tap")

	// #nosec G703 -- Simulates completed regression publication in the test-owned directory.
	if err := os.WriteFile(
		path,
		[]byte(expectedHostRegressionTAP),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	calls := 0

	owned, err := startHostConnectorWith(
		preflight,
		directory,
		func(string) error {
			return nil
		},
		func(process.Spec) (*process.Process, error) {
			calls++

			return nil, process.ErrStartFailed
		},
	)

	if !errors.Is(err, process.ErrStartFailed) ||
		owned != nil ||
		calls != 1 {
		t.Fatalf("published regression report prevented launch: %v", err)
	}

	assertHostReportTestContents(t, path, expectedHostRegressionTAP)
}

func TestHostReportDestinationLaunchCollision(t *testing.T) {
	for _, filename := range []string{
		"HOST-REGRESSION.TAP",
		"HOST-ACCEPTANCE.TAP",
	} {
		t.Run(filename, func(t *testing.T) {
			preflight, directory, _ := configurationRevalidationFixture(t)

			preflight.evidence.consolePath = filepath.Join(
				directory,
				filename,
			)

			calls := 0

			owned, err := startHostConnectorWith(
				preflight,
				directory,
				func(string) error {
					return nil
				},
				func(process.Spec) (*process.Process, error) {
					calls++

					return nil, process.ErrStartFailed
				},
			)

			if !errors.Is(err, errEvidenceDestinationCollision) {
				t.Errorf("report collision launch error = %v", err)
			}

			if owned != nil || calls != 0 {
				t.Error("report collision permitted process acquisition")
			}

			if _, err := os.Lstat(
				preflight.evidence.consolePath,
			); !errors.Is(err, os.ErrNotExist) {
				t.Error("report collision permitted console acquisition")
			}
		})
	}
}
