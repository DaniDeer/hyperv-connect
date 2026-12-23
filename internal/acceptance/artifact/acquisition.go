package artifact

import (
	"errors"
	"os"
)

var errArtifactFileChanged = errors.New(
	"artifact verification: artifact file changed",
)

// artifactFileOpener acquires a read-only artifact
// file handle from an existing filesystem root.
type artifactFileOpener func(
	root *os.Root,
	filename string,
) (*os.File, error)

// openRegularArtifactFile acquires a validated regular
// artifact file.
//
// Successful acquisition transfers file ownership to
// the caller without closing the supplied root.
func openRegularArtifactFile(
	root *os.Root,
	filename string,
) (*os.File, error) {
	return acquireRegularArtifactFile(
		root,
		filename,
		openArtifactReadOnly,
	)
}

// acquireRegularArtifactFile validates observed file
// identity around an explicitly supplied open operation.
//
// Failed acquisition releases any acquired file handle
// and returns no file handle.
func acquireRegularArtifactFile(
	root *os.Root,
	filename string,
	openFile artifactFileOpener,
) (*os.File, error) {
	expected, err := inspectRegularArtifactFile(root, filename)
	if err != nil {
		return nil, err
	}

	if openFile == nil {
		return nil, errArtifactFileUnavailable
	}

	file, err := openFile(root, filename)

	transferred := false

	defer func() {
		if file != nil && !transferred {
			_ = file.Close()
		}
	}()

	if err != nil || file == nil {
		return nil, errArtifactFileUnavailable
	}

	opened, err := file.Stat()
	if err != nil {
		return nil, errArtifactFileUnavailable
	}

	if !sameArtifactFileObservation(expected, opened) {
		return nil, errArtifactFileChanged
	}

	current, err := inspectRegularArtifactFile(root, filename)
	if err != nil {
		return nil, errArtifactFileChanged
	}

	if !sameArtifactFileObservation(opened, current) {
		return nil, errArtifactFileChanged
	}

	transferred = true

	return file, nil
}

// sameArtifactFileObservation compares regular file
// identity and independently observed metadata.
//
// Matching observations do not prove that no
// intermediate filesystem changes occurred.
func sameArtifactFileObservation(
	expected os.FileInfo,
	actual os.FileInfo,
) bool {
	return expected != nil &&
		actual != nil &&
		expected.Mode().IsRegular() &&
		actual.Mode().IsRegular() &&
		os.SameFile(expected, actual) &&
		expected.Size() == actual.Size() &&
		expected.Mode() == actual.Mode() &&
		expected.ModTime().Equal(actual.ModTime())
}
