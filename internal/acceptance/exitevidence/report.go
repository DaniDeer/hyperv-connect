// Package exitevidence defines native acceptance process exit reports.
package exitevidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

const (
	reportSchemaVersion = 1
	reportSuffix        = ".exit.json"
)

var (
	// ErrInvalidReportDestination identifies an invalid report path.
	ErrInvalidReportDestination = errors.New(
		"exit evidence: invalid report destination",
	)

	// ErrInvalidExitResult identifies an unsuccessful process exit.
	ErrInvalidExitResult = errors.New(
		"exit evidence: unsuccessful process exit",
	)

	// ErrReportExists identifies an existing report destination.
	ErrReportExists = errors.New(
		"exit evidence: report destination already exists",
	)

	// ErrReportPublicationFailed identifies a publication failure.
	ErrReportPublicationFailed = errors.New(
		"exit evidence: report publication failed",
	)
)

type report struct {
	SchemaVersion int    `json:"schemaVersion"`
	ExitCode      int    `json:"exitCode"`
	ConsoleSHA256 string `json:"consoleSHA256"`
}

// ReportPath derives the exit report destination from the canonical
// absolute console evidence path without acquiring filesystem resources.
func ReportPath(consolePath string) (string, error) {
	if !filepath.IsAbs(consolePath) ||
		filepath.Clean(consolePath) != consolePath ||
		strings.ContainsRune(consolePath, '\x00') {
		return "", ErrInvalidReportDestination
	}

	filename := filepath.Base(consolePath)

	if !filepath.IsLocal(filename) ||
		filename == "." ||
		strings.TrimSpace(filename) == "" {
		return "", ErrInvalidReportDestination
	}

	return consolePath + reportSuffix, nil
}

// Publish publishes a complete successful process exit report.
//
// The caller must supply the independently observed process exit and
// the digest of the already qualified final console evidence.
//
// Publication must not replace an existing destination.
func Publish(
	consolePath string,
	exit process.ExitResult,
	consoleDigest [sha256.Size]byte,
) error {
	if !exit.Successful || exit.Code != 0 {
		return ErrInvalidExitResult
	}

	path, err := ReportPath(consolePath)
	if err != nil {
		return err
	}

	value := report{
		SchemaVersion: reportSchemaVersion,
		ExitCode:      exit.Code,
		ConsoleSHA256: hex.EncodeToString(consoleDigest[:]),
	}

	return publishReportWith(path, value, os.Link)
}

// publishReportWith writes a complete report to a temporary file
// before publishing its final name without replacement.
//
// The temporary file is acquired in the destination directory.
// Linking the closed file establishes the final name atomically
// on filesystems supporting hardlinks.
func publishReportWith(
	path string,
	value report,
	link func(string, string) error,
) (result error) {
	if link == nil {
		return ErrReportPublicationFailed
	}

	_, err := os.Lstat(path)

	switch {
	case err == nil:
		return ErrReportExists

	case !errors.Is(err, os.ErrNotExist):
		return ErrReportPublicationFailed
	}

	// #nosec G304 G703 -- Creates a uniquely named temporary file in the validated evidence destination directory.
	temporary, err := os.CreateTemp(
		filepath.Dir(path),
		".hvc-exit-report-*",
	)
	if err != nil {
		return ErrReportPublicationFailed
	}

	temporaryPath := temporary.Name()

	defer func() {
		// #nosec G703 -- Removes only the temporary filename returned by CreateTemp.
		if err := os.Remove(temporaryPath); err != nil &&
			!errors.Is(err, os.ErrNotExist) {
			result = errors.Join(result, ErrReportPublicationFailed)
		}
	}()

	writeErr := json.NewEncoder(temporary).Encode(value)

	if writeErr == nil {
		writeErr = temporary.Sync()
	}

	closeErr := temporary.Close()

	if writeErr != nil || closeErr != nil {
		return ErrReportPublicationFailed
	}

	if err := link(temporaryPath, path); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrReportExists
		}

		// Some operating systems report a different error when
		// the competing destination is a directory or link.
		if _, statErr := os.Lstat(path); statErr == nil {
			return ErrReportExists
		}

		return ErrReportPublicationFailed
	}

	return nil
}
