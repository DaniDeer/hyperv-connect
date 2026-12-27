package reportfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func assertReportFileContents(
	t *testing.T,
	path string,
	expected []byte,
) {
	t.Helper()

	// #nosec G304 -- Reads a report in a test-owned directory.
	actual, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if string(actual) != string(expected) {
		t.Fatalf("report = %q, want %q", actual, expected)
	}
}

func assertReportFileEntries(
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

func TestReportFilePublishValid(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "report.tap")

	contents := []byte("TAP version 13\nok 1 - Qualified\n1..1\n")

	if err := Publish(path, contents); err != nil {
		t.Fatalf("report publication failed: %v", err)
	}

	assertReportFileContents(t, path, contents)
	assertReportFileEntries(t, directory, 1)

	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}

	if !info.Mode().IsRegular() {
		t.Fatal("published report is not a regular file")
	}

	if runtime.GOOS != "windows" &&
		info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("unexpected report permissions: %v", info.Mode())
	}
}

func TestReportFileInvalidDestination(t *testing.T) {
	directory := t.TempDir()

	for _, path := range []string{
		"",
		"relative.tap",
		directory + string(os.PathSeparator),
		filepath.Join(directory, "   "),
		filepath.Join(directory, "report\x00.tap"),
		directory + string(os.PathSeparator) + ".." +
			string(os.PathSeparator) + "report.tap",
	} {
		err := Publish(path, []byte("report\n"))

		if !errors.Is(err, ErrInvalidDestination) {
			t.Errorf("invalid destination %q: %v", path, err)
		}
	}

	assertReportFileEntries(t, directory, 0)
}

func TestReportFileInvalidContent(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "report.tap")

	for _, contents := range [][]byte{nil, {}} {
		if err := Publish(path, contents); !errors.Is(
			err,
			ErrInvalidContent,
		) {
			t.Errorf("empty report error = %v", err)
		}
	}

	assertReportFileEntries(t, directory, 0)
}

func TestReportFileExistingDestination(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "report.tap")
	original := []byte("independent existing report\n")

	// #nosec G703 -- Creates a fixed fixture in a test-owned directory.
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}

	err := Publish(path, []byte("replacement report\n"))

	if !errors.Is(err, ErrExists) {
		t.Fatalf("existing report publication error = %v", err)
	}

	assertReportFileContents(t, path, original)
	assertReportFileEntries(t, directory, 1)
}

func TestReportFileExistingDirectory(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "report.tap")

	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := Publish(path, []byte("report\n")); !errors.Is(
		err,
		ErrExists,
	) {
		t.Fatalf("existing directory publication error = %v", err)
	}

	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		t.Fatal("existing directory was modified")
	}

	assertReportFileEntries(t, directory, 1)
}

func TestReportFileExistingSymbolicLink(t *testing.T) {
	directory := t.TempDir()
	target := filepath.Join(directory, "missing-target")
	path := filepath.Join(directory, "report.tap")

	if err := os.Symlink(target, path); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symbolic link creation unavailable: %v", err)
		}

		t.Fatal(err)
	}

	if err := Publish(path, []byte("report\n")); !errors.Is(
		err,
		ErrExists,
	) {
		t.Fatalf("existing symbolic link publication error = %v", err)
	}

	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("existing symbolic link was modified")
	}

	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("symbolic link target was unexpectedly created")
	}

	assertReportFileEntries(t, directory, 1)
}

func TestReportFileUnavailableParent(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "missing", "report.tap")

	if err := Publish(path, []byte("report\n")); !errors.Is(
		err,
		ErrPublicationFailed,
	) {
		t.Fatalf("unavailable parent publication error = %v", err)
	}

	assertReportFileEntries(t, directory, 0)
}

func TestReportFileCompleteBeforeLink(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "report.tap")
	contents := []byte("complete report contents\n")

	calls := 0

	err := PublishWithLink(
		path,
		contents,
		func(temporary, destination string) error {
			calls++

			if filepath.Dir(temporary) != directory {
				t.Fatal("temporary report belongs to another directory")
			}

			if destination != path || temporary == destination {
				t.Fatal("incorrect report publication paths")
			}

			if _, err := os.Lstat(destination); !errors.Is(
				err,
				os.ErrNotExist,
			) {
				t.Fatal("destination visible before publication")
			}

			assertReportFileContents(t, temporary, contents)

			return os.Link(temporary, destination)
		},
	)

	if err != nil || calls != 1 {
		t.Fatalf("publication = %d calls, %v", calls, err)
	}

	assertReportFileContents(t, path, contents)
	assertReportFileEntries(t, directory, 1)
}

func TestReportFileLinkFailure(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "report.tap")
	contents := []byte("complete report contents\n")

	calls := 0

	err := PublishWithLink(
		path,
		contents,
		func(temporary, destination string) error {
			calls++

			assertReportFileContents(t, temporary, contents)

			return errors.New("synthetic publication failure")
		},
	)

	if !errors.Is(err, ErrPublicationFailed) || calls != 1 {
		t.Fatalf("publication failure = %d calls, %v", calls, err)
	}

	assertReportFileEntries(t, directory, 0)
}

func TestReportFileCompetingDestination(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "report.tap")
	original := []byte("independent concurrent report\n")

	err := PublishWithLink(
		path,
		[]byte("new report\n"),
		func(temporary, destination string) error {
			// #nosec G703 -- Creates a competing report in a test-owned directory.
			if err := os.WriteFile(destination, original, 0o600); err != nil {
				t.Fatal(err)
			}

			return os.Link(temporary, destination)
		},
	)

	if !errors.Is(err, ErrExists) {
		t.Fatalf("competing report error = %v", err)
	}

	assertReportFileContents(t, path, original)
	assertReportFileEntries(t, directory, 1)
}

func TestReportFileMissingLinkOperation(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "report.tap")

	err := PublishWithLink(path, []byte("report\n"), nil)

	if !errors.Is(err, ErrPublicationFailed) {
		t.Fatalf("missing link operation error = %v", err)
	}

	assertReportFileEntries(t, directory, 0)
}

func TestReportFileConcurrentPublication(t *testing.T) {
	const workers = 16

	directory := t.TempDir()
	path := filepath.Join(directory, "report.tap")

	type result struct {
		contents []byte
		err      error
	}

	start := make(chan struct{})
	results := make(chan result, workers)

	for i := range workers {
		go func(index int) {
			contents := []byte(fmt.Sprintf("report %d\n", index))

			<-start

			results <- result{
				contents: contents,
				err:      Publish(path, contents),
			}
		}(i)
	}

	close(start)

	successes := 0
	var winner []byte

	for range workers {
		publication := <-results

		switch {
		case publication.err == nil:
			successes++
			winner = publication.contents

		case errors.Is(publication.err, ErrExists):
			// Another publication owns the destination.

		default:
			t.Errorf("unexpected publication error: %v", publication.err)
		}
	}

	if successes != 1 {
		t.Fatalf("successful publications = %d, want 1", successes)
	}

	assertReportFileContents(t, path, winner)
	assertReportFileEntries(t, directory, 1)
}
