// Package reportfile publishes complete native acceptance reports
// without replacing existing destination files.
package reportfile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var (
	// ErrInvalidDestination identifies an invalid report path.
	ErrInvalidDestination = errors.New(
		"report publication: invalid destination",
	)

	// ErrInvalidContent identifies an empty report.
	ErrInvalidContent = errors.New(
		"report publication: invalid content",
	)

	// ErrExists identifies an existing report destination.
	ErrExists = errors.New(
		"report publication: destination already exists",
	)

	// ErrPublicationFailed identifies a filesystem publication failure.
	ErrPublicationFailed = errors.New(
		"report publication: failed",
	)
)

// Publish publishes complete report contents without replacement.
//
// The destination must be an absolute, normalized file path.
// Empty report contents are rejected.
//
// Publication uses a private temporary file in the destination
// directory and requires filesystem support for hardlinks.
func Publish(path string, contents []byte) error {
	return PublishWithLink(path, contents, os.Link)
}

// PublishWithLink publishes report contents using the supplied
// no-replacement hardlink operation.
//
// The link operation must provide the semantics of os.Link.
// It is called only after the complete temporary report has
// been written, synchronized, and closed.
//
// Temporary cleanup is attempted on every return path after
// acquisition. A cleanup failure is returned even if the complete
// report has already been published.
func PublishWithLink(
	path string,
	contents []byte,
	link func(string, string) error,
) (result error) {
	if !validDestination(path) {
		return ErrInvalidDestination
	}

	if len(contents) == 0 {
		return ErrInvalidContent
	}

	if link == nil {
		return ErrPublicationFailed
	}

	_, err := os.Lstat(path)

	switch {
	case err == nil:
		return ErrExists

	case !errors.Is(err, os.ErrNotExist):
		return ErrPublicationFailed
	}

	// #nosec G304 G703 -- Creates a uniquely named private temporary file in the validated destination directory.
	temporary, err := os.CreateTemp(
		filepath.Dir(path),
		".hvc-report-*",
	)
	if err != nil {
		return ErrPublicationFailed
	}

	temporaryPath := temporary.Name()

	defer func() {
		// #nosec G703 -- Removes only the temporary filename returned by CreateTemp.
		if err := os.Remove(temporaryPath); err != nil &&
			!errors.Is(err, os.ErrNotExist) {
			result = errors.Join(result, ErrPublicationFailed)
		}
	}()

	if err := writeCompleteReport(temporary, contents); err != nil {
		return err
	}

	if err := link(temporaryPath, path); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrExists
		}

		// A competing directory or symbolic link may produce
		// an operating-system-specific error instead of ErrExist.
		if _, statErr := os.Lstat(path); statErr == nil {
			return ErrExists
		}

		return ErrPublicationFailed
	}

	return nil
}

func validDestination(path string) bool {
	if !filepath.IsAbs(path) ||
		filepath.Clean(path) != path ||
		strings.ContainsRune(path, '\x00') {
		return false
	}

	filename := filepath.Base(path)

	return filepath.IsLocal(filename) &&
		filename != "." &&
		strings.TrimSpace(filename) != ""
}

// writeCompleteReport closes the acquired file on both successful
// and unsuccessful writes. os.File.Write reports an error for an
// incomplete write.
func writeCompleteReport(file *os.File, contents []byte) error {
	_, writeErr := file.Write(contents)

	if writeErr == nil {
		writeErr = file.Sync()
	}

	closeErr := file.Close()

	if writeErr != nil || closeErr != nil {
		return ErrPublicationFailed
	}

	return nil
}
