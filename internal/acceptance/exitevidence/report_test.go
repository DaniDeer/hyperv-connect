package exitevidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

func successfulExit() process.ExitResult {
	return process.ExitResult{
		Code:       0,
		Successful: true,
	}
}

func exitReportTestDigest() [sha256.Size]byte {
	return sha256.Sum256([]byte("qualified console evidence\n"))
}

func readExitReport(t *testing.T, path string) report {
	t.Helper()

	// #nosec G304 -- Reads a report inside the test-owned directory.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	var raw map[string]json.RawMessage

	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("invalid exit report JSON: %v", err)
	}

	if len(raw) != 3 ||
		raw["schemaVersion"] == nil ||
		raw["exitCode"] == nil ||
		raw["consoleSHA256"] == nil {
		t.Fatal("unexpected exit report schema")
	}

	var result report

	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}

	return result
}

func assertExitReportContents(
	t *testing.T,
	path string,
	digest [sha256.Size]byte,
) {
	t.Helper()

	got := readExitReport(t, path)

	want := report{
		SchemaVersion: 1,
		ExitCode:      0,
		ConsoleSHA256: hex.EncodeToString(digest[:]),
	}

	if got != want {
		t.Fatalf("exit report = %+v, want %+v", got, want)
	}
}

func TestExitReportPathValid(t *testing.T) {
	directory := t.TempDir()

	for _, filename := range []string{
		"host-acceptance.log",
		"host console.jsonl",
		"console",
	} {
		consolePath := filepath.Join(directory, filename)

		got, err := ReportPath(consolePath)

		if err != nil || got != consolePath+".exit.json" {
			t.Fatalf("ReportPath() = %q, %v", got, err)
		}
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 0 {
		t.Fatal("report path derivation modified filesystem")
	}
}

func TestExitReportPathInvalid(t *testing.T) {
	directory := t.TempDir()

	for _, path := range []string{
		"",
		"console.log",
		filepath.Join("relative", "console.log"),
		directory + string(os.PathSeparator),
		directory + string(os.PathSeparator) + ".." +
			string(os.PathSeparator) + "console.log",
		filepath.Join(directory, "console\x00.log"),
		filepath.Join(directory, "   "),
	} {
		got, err := ReportPath(path)

		if !errors.Is(err, ErrInvalidReportDestination) || got != "" {
			t.Fatalf("invalid report path accepted: %q, %v", got, err)
		}
	}
}

func TestExitReportPublishValid(t *testing.T) {
	directory := t.TempDir()
	consolePath := filepath.Join(directory, "host.log")
	digest := exitReportTestDigest()

	if err := Publish(consolePath, successfulExit(), digest); err != nil {
		t.Fatalf("Publish() failed: %v", err)
	}

	path := consolePath + ".exit.json"

	assertExitReportContents(t, path, digest)

	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}

	if !info.Mode().IsRegular() {
		t.Fatal("exit report is not a regular file")
	}

	if runtime.GOOS != "windows" &&
		info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("unexpected report permissions: %v", info.Mode())
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatal("publication left unexpected temporary resources")
	}
}

func TestExitReportPublishInvalidExit(t *testing.T) {
	directory := t.TempDir()
	consolePath := filepath.Join(directory, "host.log")

	for _, result := range []process.ExitResult{
		{},
		{Code: 1},
		{Code: -1},
		{Code: 1, Successful: true},
		{Code: 0, Successful: false},
	} {
		err := Publish(consolePath, result, exitReportTestDigest())

		if !errors.Is(err, ErrInvalidExitResult) {
			t.Fatalf("invalid exit %+v: %v", result, err)
		}
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 0 {
		t.Fatal("invalid exit produced evidence resources")
	}
}

func TestExitReportPublishExisting(t *testing.T) {
	directory := t.TempDir()
	consolePath := filepath.Join(directory, "host.log")
	path := consolePath + ".exit.json"

	original := []byte("existing independent exit evidence")

	// #nosec G703 -- Creates a fixed fixture in a test-owned directory.
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}

	err := Publish(
		consolePath,
		successfulExit(),
		exitReportTestDigest(),
	)

	if !errors.Is(err, ErrReportExists) {
		t.Fatalf("existing exit report error = %v", err)
	}

	// #nosec G304 -- Reads a fixed fixture in a test-owned directory.
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != string(original) {
		t.Fatal("existing report was modified")
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 1 {
		t.Fatal("failed publication left temporary resources")
	}
}

func TestExitReportPublishExistingDirectory(t *testing.T) {
	consolePath := filepath.Join(t.TempDir(), "host.log")
	path := consolePath + ".exit.json"

	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}

	err := Publish(
		consolePath,
		successfulExit(),
		exitReportTestDigest(),
	)

	if !errors.Is(err, ErrReportExists) {
		t.Fatalf("existing directory error = %v", err)
	}

	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		t.Fatal("existing directory was modified")
	}
}

func TestExitReportPublishSymbolicLink(t *testing.T) {
	directory := t.TempDir()
	consolePath := filepath.Join(directory, "host.log")
	target := filepath.Join(directory, "missing-target")
	path := consolePath + ".exit.json"

	if err := os.Symlink(target, path); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symbolic link creation unavailable: %v", err)
		}

		t.Fatal(err)
	}

	err := Publish(
		consolePath,
		successfulExit(),
		exitReportTestDigest(),
	)

	if !errors.Is(err, ErrReportExists) {
		t.Fatalf("symbolic link destination error = %v", err)
	}

	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("existing symbolic link was modified")
	}

	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("symbolic link target was unexpectedly created")
	}
}

func TestExitReportPublishUnavailableParent(t *testing.T) {
	directory := t.TempDir()

	consolePath := filepath.Join(
		directory,
		"missing",
		"host.log",
	)

	err := Publish(
		consolePath,
		successfulExit(),
		exitReportTestDigest(),
	)

	if !errors.Is(err, ErrReportPublicationFailed) {
		t.Fatalf("unavailable report parent error = %v", err)
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 0 {
		t.Fatal("publication created missing parent resources")
	}
}

func TestExitReportPublishInvalidPath(t *testing.T) {
	err := Publish(
		"relative-console.log",
		successfulExit(),
		exitReportTestDigest(),
	)

	if !errors.Is(err, ErrInvalidReportDestination) {
		t.Fatalf("invalid publication path error = %v", err)
	}
}

func TestExitReportPublishConcurrent(t *testing.T) {
	const workers = 16

	directory := t.TempDir()
	consolePath := filepath.Join(directory, "host.log")

	type publication struct {
		digest [sha256.Size]byte
		err    error
	}

	start := make(chan struct{})
	results := make(chan publication, workers)

	for i := range workers {
		go func(index int) {
			digest := sha256.Sum256([]byte(
				fmt.Sprintf("qualified evidence %d", index),
			))

			<-start

			results <- publication{
				digest: digest,
				err: Publish(
					consolePath,
					successfulExit(),
					digest,
				),
			}
		}(i)
	}

	close(start)

	successes := 0
	var winner [sha256.Size]byte

	for range workers {
		result := <-results

		switch {
		case result.err == nil:
			successes++
			winner = result.digest

		case errors.Is(result.err, ErrReportExists):
			// A competing successful publication owns the destination.

		default:
			t.Errorf("unexpected publication error: %v", result.err)
		}
	}

	if successes != 1 {
		t.Fatalf("successful publications = %d, want 1", successes)
	}

	assertExitReportContents(
		t,
		consolePath+".exit.json",
		winner,
	)

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 1 ||
		!strings.HasSuffix(entries[0].Name(), ".exit.json") {
		t.Fatal("concurrent publication left temporary resources")
	}
}
