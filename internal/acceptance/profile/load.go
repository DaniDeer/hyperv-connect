package profile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

var (
	errProfileFile = fmt.Errorf(
		"%w: invalid profile file",
		ErrInvalidProfile,
	)

	errProfileFileClose = fmt.Errorf(
		"%w: profile file close failed",
		ErrInvalidProfile,
	)
)

type profileFile interface {
	io.ReadCloser
	Stat() (os.FileInfo, error)
}

// Load reads and validates an explicitly selected local profile file.
func Load(path string, expectedRole Role) (Profile, error) {
	resolved, err := resolveProfileFilename(path)
	if err != nil {
		return Profile{}, err
	}

	expected, err := os.Lstat(resolved)
	if err != nil || !expected.Mode().IsRegular() {
		return Profile{}, errProfileFile
	}

	file, err := openProfileFile(resolved)
	if err != nil {
		return Profile{}, errProfileFile
	}

	return decodeOpenedProfile(
		file,
		expected,
		filepath.Dir(resolved),
		expectedRole,
	)
}

// resolveProfileFilename resolves the operator-selected profile path.
func resolveProfileFilename(path string) (string, error) {
	if !validDirectorySetting(path) {
		return "", errProfileFile
	}

	if filepath.IsAbs(path) {
		return filepath.Clean(path), nil
	}

	base, err := os.Getwd()
	if err != nil {
		return "", errProfileFile
	}

	resolved, err := resolveDirectory(base, path)
	if err != nil {
		return "", errProfileFile
	}

	return resolved, nil
}

// decodeOpenedProfile owns validation and release of an acquired file.
func decodeOpenedProfile(
	file profileFile,
	expected os.FileInfo,
	baseDirectory string,
	expectedRole Role,
) (Profile, error) {
	var result Profile
	var validationErr error

	observed, err := file.Stat()

	if err != nil ||
		!observed.Mode().IsRegular() ||
		!os.SameFile(expected, observed) {
		validationErr = errProfileFile
	} else {
		result, validationErr = Decode(
			file,
			baseDirectory,
			expectedRole,
		)
	}

	if err := file.Close(); err != nil {
		validationErr = errors.Join(
			validationErr,
			errProfileFileClose,
		)
	}

	if validationErr != nil {
		return Profile{}, validationErr
	}

	return result, nil
}
