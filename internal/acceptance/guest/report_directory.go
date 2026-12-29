package guest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

var (
	errGuestReportDirectory = errors.New(
		"guest report directory unavailable",
	)
	errGuestReportDirectoryPath = errors.New(
		"invalid guest report directory path",
	)
	errGuestReportDirectoryParent = errors.New(
		"invalid guest report directory parent",
	)
	errGuestReportDirectoryExists = errors.New(
		"guest report directory already exists",
	)
)

type guestReportDirectoryInspect func(
	string,
) (os.FileInfo, error)

type guestReportDirectoryCreate func(
	string,
	os.FileMode,
) error

// validGuestReportDirectoryPath rejects ambiguous destinations and
// requires a normalized absolute path below a filesystem root.
func validGuestReportDirectoryPath(destination string) bool {
	return filepath.IsAbs(destination) &&
		filepath.Clean(destination) == destination &&
		filepath.Dir(destination) != destination &&
		strings.TrimSpace(filepath.Base(destination)) != "" &&
		strings.IndexFunc(destination, unicode.IsControl) == -1
}

// validateGuestReportDirectory observes the destination without
// creating or modifying filesystem resources.
func validateGuestReportDirectory(
	ctx context.Context,
	destination string,
) error {
	return validateGuestReportDirectoryWith(
		ctx,
		destination,
		os.Lstat,
	)
}

func validateGuestReportDirectoryWith(
	ctx context.Context,
	destination string,
	inspect guestReportDirectoryInspect,
) error {
	if ctx == nil || inspect == nil {
		return errGuestReportDirectory
	}

	if err := ctx.Err(); err != nil {
		return errors.Join(errGuestReportDirectory, err)
	}

	if !validGuestReportDirectoryPath(destination) {
		return errors.Join(
			errGuestReportDirectory,
			errGuestReportDirectoryPath,
		)
	}

	parent, err := inspect(filepath.Dir(destination))

	if cancelled := ctx.Err(); cancelled != nil {
		return errors.Join(
			errGuestReportDirectory,
			err,
			cancelled,
		)
	}

	if err != nil ||
		parent == nil ||
		!parent.IsDir() ||
		parent.Mode()&os.ModeSymlink != 0 {
		return errors.Join(
			errGuestReportDirectory,
			errGuestReportDirectoryParent,
			err,
		)
	}

	existing, err := inspect(destination)

	if cancelled := ctx.Err(); cancelled != nil {
		return errors.Join(
			errGuestReportDirectory,
			err,
			cancelled,
		)
	}

	if err == nil {
		if existing == nil {
			return errGuestReportDirectory
		}

		return errors.Join(
			errGuestReportDirectory,
			errGuestReportDirectoryExists,
		)
	}

	// Only an unambiguous native absence permits creation.
	// An aggregate error containing an absence error may also
	// represent an independent filesystem failure.
	if existing == nil && os.IsNotExist(err) {
		return nil
	}

	return errors.Join(errGuestReportDirectory, err)
}

// createGuestReportDirectory exclusively creates a private report
// directory under an existing trusted parent.
//
// The returned ownership flag indicates whether directory creation
// succeeded, including when cancellation occurs immediately afterward.
func createGuestReportDirectory(
	ctx context.Context,
	destination string,
) (bool, error) {
	return createGuestReportDirectoryWith(
		ctx,
		destination,
		os.Lstat,
		os.Mkdir,
	)
}

func createGuestReportDirectoryWith(
	ctx context.Context,
	destination string,
	inspect guestReportDirectoryInspect,
	create guestReportDirectoryCreate,
) (bool, error) {
	if ctx == nil || inspect == nil || create == nil {
		return false, errGuestReportDirectory
	}

	if err := validateGuestReportDirectoryWith(
		ctx,
		destination,
		inspect,
	); err != nil {
		return false, err
	}

	if err := ctx.Err(); err != nil {
		return false, errors.Join(errGuestReportDirectory, err)
	}

	// Creation must be exclusive. Never replace an existing
	// resource or create missing parent directories.
	err := create(destination, 0o700)

	if err != nil {
		if os.IsExist(err) {
			return false, errors.Join(
				errGuestReportDirectory,
				errGuestReportDirectoryExists,
				err,
				ctx.Err(),
			)
		}

		return false, errors.Join(
			errGuestReportDirectory,
			err,
			ctx.Err(),
		)
	}

	// Preserve the acquisition result even when cancellation
	// occurs after the successful filesystem operation.
	if err := ctx.Err(); err != nil {
		return true, errors.Join(errGuestReportDirectory, err)
	}

	return true, nil
}
