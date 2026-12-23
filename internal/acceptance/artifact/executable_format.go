package artifact

import (
	"debug/pe"
	"errors"
	"io"
)

var errInvalidWindowsExecutable = errors.New(
	"artifact verification: invalid Windows executable format",
)

// validateWindowsExecutable validates the structural
// prerequisites of a Windows AMD64 executable image.
//
// Validation does not execute the artifact or acquire
// ownership of the supplied reader.
func validateWindowsExecutable(
	reader io.ReaderAt,
) error {
	if reader == nil {
		return errInvalidWindowsExecutable
	}

	var signature [2]byte

	if _, err := reader.ReadAt(signature[:], 0); err != nil {
		return errInvalidWindowsExecutable
	}

	if signature != [2]byte{'M', 'Z'} {
		return errInvalidWindowsExecutable
	}

	image, err := pe.NewFile(reader)
	if err != nil {
		return errInvalidWindowsExecutable
	}

	if image.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return errInvalidWindowsExecutable
	}

	if _, ok := image.OptionalHeader.(*pe.OptionalHeader64); !ok {
		return errInvalidWindowsExecutable
	}

	if image.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE == 0 {
		return errInvalidWindowsExecutable
	}

	if image.Characteristics&pe.IMAGE_FILE_DLL != 0 {
		return errInvalidWindowsExecutable
	}

	if len(image.Sections) == 0 {
		return errInvalidWindowsExecutable
	}

	return nil
}
