package host

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

func TestHostExitEvidenceExistingReport(t *testing.T) {
	directory := t.TempDir()
	settings := evidenceHostProfile(t, directory)

	path := filepath.Join(
		directory,
		settings.Evidence.ConsoleLog+".exit.json",
	)

	// #nosec G703 -- Creates a fixed report fixture in a test-owned directory.
	if err := os.WriteFile(path, []byte("existing report"), 0o600); err != nil {
		t.Fatal(err)
	}

	destinations, err := prepareEvidenceDestinations(
		settings,
		evidenceLoggingSettings(t, acceptanceTelemetryConfig()),
	)

	if !errors.Is(err, errEvidenceDestinationExists) {
		t.Fatalf("existing exit evidence error = %v", err)
	}

	if destinations != (evidenceDestinations{}) {
		t.Fatal("invalid preflight returned qualified destinations")
	}

	// #nosec G304 -- Reads a fixed report fixture in a test-owned directory.
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "existing report" {
		t.Fatal("existing exit evidence was modified")
	}
}

func TestHostExitEvidenceDestinationCollision(t *testing.T) {
	for _, uppercase := range []bool{false, true} {
		directory := t.TempDir()
		settings := evidenceHostProfile(t, directory)
		declared := acceptanceTelemetryConfig()

		filename := settings.Evidence.ConsoleLog + ".exit.json"

		if uppercase {
			filename = strings.ToUpper(filename)
		}

		settings.Evidence.FileLog = filename
		declared.Logging.File.Path = filename

		destinations, err := prepareEvidenceDestinations(
			settings,
			evidenceLoggingSettings(t, declared),
		)

		if !errors.Is(err, errEvidenceDestinationCollision) {
			t.Fatalf("exit destination collision error = %v", err)
		}

		if destinations != (evidenceDestinations{}) {
			t.Fatal("collision returned qualified destinations")
		}

		entries, err := os.ReadDir(directory)
		if err != nil {
			t.Fatal(err)
		}

		if len(entries) != 0 {
			t.Fatal("collision validation created evidence resources")
		}
	}
}

func TestHostExitEvidenceLaunchRevalidation(t *testing.T) {
	preflight, directory, _ := configurationRevalidationFixture(t)

	path := preflight.evidence.consolePath + ".exit.json"

	// #nosec G703 -- Simulates a report created after successful preflight.
	if err := os.WriteFile(path, []byte("existing report"), 0o600); err != nil {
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
		t.Errorf("existing report launch error = %v", err)
	}

	if owned != nil || calls != 0 {
		t.Error("conflicting exit evidence permitted process acquisition")
	}

	if _, err := os.Lstat(
		preflight.evidence.consolePath,
	); !errors.Is(err, os.ErrNotExist) {
		t.Error("conflicting exit evidence permitted console acquisition")
	}

	// #nosec G304 -- Reads a fixed report fixture in a test-owned directory.
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "existing report" {
		t.Fatal("existing exit evidence was modified")
	}
}
