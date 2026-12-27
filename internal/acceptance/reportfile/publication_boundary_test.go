package reportfile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestReportFileCompetingDirectoryLinkError(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "report.tap")

	err := PublishWithLink(
		path,
		[]byte("report\n"),
		func(temporary, destination string) error {
			if err := os.Mkdir(destination, 0o700); err != nil {
				t.Fatal(err)
			}

			return errors.New("platform-specific competing destination")
		},
	)

	if !errors.Is(err, ErrExists) {
		t.Fatalf("competing directory error = %v", err)
	}

	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		t.Fatal("competing directory was modified")
	}

	assertReportFileEntries(t, directory, 1)
}

func TestReportFileCleanupFailureAfterPublication(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "report.tap")
	contents := []byte("complete report\n")

	err := PublishWithLink(
		path,
		contents,
		func(temporary, destination string) error {
			if err := os.Link(temporary, destination); err != nil {
				t.Fatal(err)
			}

			// Replace the temporary name with a nonempty directory
			// to simulate an unsuccessful cleanup operation.
			// #nosec G703 -- Modifies the test-owned temporary name.
			if err := os.Remove(temporary); err != nil {
				t.Fatal(err)
			}

			if err := os.Mkdir(temporary, 0o700); err != nil {
				t.Fatal(err)
			}

			// #nosec G703 -- Creates a cleanup-failure fixture in the test-owned directory.
			return os.WriteFile(
				filepath.Join(temporary, "retained"),
				[]byte("fixture"),
				0o600,
			)
		},
	)

	if !errors.Is(err, ErrPublicationFailed) {
		t.Fatalf("cleanup failure error = %v", err)
	}

	// Publication may already have succeeded. Cleanup failure
	// must not remove or modify the complete destination report.
	assertReportFileContents(t, path, contents)
}

func TestReportFileWriteFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "closed-report")

	file, err := os.Create(path) // #nosec G304 -- Test-owned temporary publication path.
	if err != nil {
		t.Fatal(err)
	}

	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	if err := writeCompleteReport(
		file,
		[]byte("report\n"),
	); !errors.Is(err, ErrPublicationFailed) {
		t.Fatalf("closed file write error = %v", err)
	}
}
