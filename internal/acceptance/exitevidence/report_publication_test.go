package exitevidence

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func exitReportPublicationFixture() report {
	digest := exitReportTestDigest()

	return report{
		SchemaVersion: reportSchemaVersion,
		ExitCode:      0,
		ConsoleSHA256: hex.EncodeToString(digest[:]),
	}
}

func TestExitReportCompleteBeforePublication(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "host.log.exit.json")

	calls := 0

	err := publishReportWith(
		path,
		exitReportPublicationFixture(),
		func(temporary, destination string) error {
			calls++

			if filepath.Dir(temporary) != directory {
				t.Fatal("temporary report belongs to another directory")
			}

			if destination != path {
				t.Fatal("unexpected report publication destination")
			}

			if _, err := os.Lstat(destination); !errors.Is(
				err, os.ErrNotExist,
			) {
				t.Fatal("report was visible before publication")
			}

			assertExitReportContents(
				t,
				temporary,
				exitReportTestDigest(),
			)

			return os.Link(temporary, destination)
		},
	)

	if err != nil || calls != 1 {
		t.Fatalf("publication = %d calls, %v", calls, err)
	}

	assertExitReportContents(
		t,
		path,
		exitReportTestDigest(),
	)
}

func TestExitReportPublicationFailureCleanup(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "host.log.exit.json")

	err := publishReportWith(
		path,
		exitReportPublicationFixture(),
		func(temporary, destination string) error {
			assertExitReportContents(
				t,
				temporary,
				exitReportTestDigest(),
			)

			if _, err := os.Lstat(destination); !errors.Is(
				err, os.ErrNotExist,
			) {
				t.Fatal("destination unexpectedly exists")
			}

			return errors.New("synthetic filesystem publication failure")
		},
	)

	if !errors.Is(err, ErrReportPublicationFailed) {
		t.Fatalf("publication failure error = %v", err)
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 0 {
		t.Fatal("failed publication left incomplete evidence")
	}
}

func TestExitReportDestinationAppearsDuringPublication(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "host.log.exit.json")

	existing := []byte("independent concurrent publication")

	err := publishReportWith(
		path,
		exitReportPublicationFixture(),
		func(temporary, destination string) error {
			// #nosec G703 -- Simulates a competing publication in the test-owned directory.
			if err := os.WriteFile(destination, existing, 0o600); err != nil {
				t.Fatal(err)
			}

			return os.Link(temporary, destination)
		},
	)

	if !errors.Is(err, ErrReportExists) {
		t.Fatalf("competing destination publication error = %v", err)
	}

	// #nosec G304 -- Reads the competing publication in the test-owned directory.
	data, err := os.ReadFile(path)
	if err != nil || string(data) != string(existing) {
		t.Fatal("competing report was replaced or modified")
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 1 ||
		entries[0].Name() != filepath.Base(path) {
		t.Fatal("competing publication left temporary resources")
	}
}
