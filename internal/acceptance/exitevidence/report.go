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
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/reportfile"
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

// publishReportWith preserves the exit evidence encoding and error
// contract while delegating filesystem publication to reportfile.
func publishReportWith(
	path string,
	value report,
	link func(string, string) error,
) error {
	contents, err := json.Marshal(value)
	if err != nil {
		return ErrReportPublicationFailed
	}

	contents = append(contents, '\n')

	err = reportfile.PublishWithLink(path, contents, link)
	if err == nil {
		return nil
	}

	if errors.Is(err, reportfile.ErrExists) {
		if errors.Is(err, reportfile.ErrPublicationFailed) {
			return errors.Join(
				ErrReportExists,
				ErrReportPublicationFailed,
			)
		}

		return ErrReportExists
	}

	return ErrReportPublicationFailed
}
