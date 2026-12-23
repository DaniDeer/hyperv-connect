package artifact

import "os"

// artifactReadOperation observes an acquired artifact
// without acquiring ownership of its file handle.
type artifactReadOperation func(*os.File) error

// observeArtifactFile executes a read operation against
// an acquired regular artifact file.
//
// A non-nil expected observation must match the acquired
// file before the read operation is invoked.
//
// Successful observation requires unchanged file identity
// and successful file cleanup. Root ownership remains
// with the caller.
func observeArtifactFile(
	root *os.Root,
	filename string,
	expected os.FileInfo,
	operation artifactReadOperation,
	closeFile artifactFileCloser,
) (os.FileInfo, error) {
	return observeArtifactFileWithValidation(
		root,
		filename,
		expected,
		operation,
		nil,
		closeFile,
	)
}

// observeArtifactFileWithValidation additionally performs
// an optional validation after the final file observation
// and before releasing the acquired file handle.
//
// Validation failure remains the primary failure if
// subsequent file cleanup also fails.
func observeArtifactFileWithValidation(
	root *os.Root,
	filename string,
	expected os.FileInfo,
	operation artifactReadOperation,
	validate func() error,
	closeFile artifactFileCloser,
) (result os.FileInfo, err error) {
	if operation == nil {
		return nil, errArtifactReadFailure
	}

	if closeFile == nil {
		return nil, errArtifactCloseFailure
	}

	file, err := openRegularArtifactFile(root, filename)
	if err != nil {
		return nil, err
	}

	defer func() {
		if closeErr := closeFile(file); closeErr != nil && err == nil {
			result = nil
			err = errArtifactCloseFailure
		}
	}()

	before, err := file.Stat()
	if err != nil {
		return nil, errArtifactFileUnavailable
	}

	if expected != nil &&
		!sameArtifactFileObservation(expected, before) {
		return nil, errArtifactFileChanged
	}

	if err := operation(file); err != nil {
		return nil, err
	}

	after, err := file.Stat()
	if err != nil ||
		!sameArtifactFileObservation(before, after) {
		return nil, errArtifactFileChanged
	}

	current, err := inspectRegularArtifactFile(
		root,
		filename,
	)
	if err != nil ||
		!sameArtifactFileObservation(after, current) {
		return nil, errArtifactFileChanged
	}

	if validate != nil {
		if err := validate(); err != nil {
			return nil, err
		}
	}

	return after, nil
}
