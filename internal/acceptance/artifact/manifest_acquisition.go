package artifact

import "os"

// loadChecksumManifest acquires and reads the canonical
// checksum manifest within the artifact directory.
func loadChecksumManifest(
	root *os.Root,
) ([]manifestEntry, error) {
	return loadChecksumManifestWith(root, (*os.File).Close)
}

// loadChecksumManifestWith observes the checksum manifest
// without acquiring ownership of the artifact directory.
//
// No partially validated result is returned on failure.
func loadChecksumManifestWith(
	root *os.Root,
	closeFile artifactFileCloser,
) ([]manifestEntry, error) {
	var entries []manifestEntry

	_, err := observeArtifactFile(
		root,
		checksumManifestFilename,
		nil,
		func(file *os.File) error {
			parsed, err := readChecksumManifest(file)
			if err != nil {
				return err
			}

			entries = parsed

			return nil
		},
		closeFile,
	)
	if err != nil {
		return nil, err
	}

	return entries, nil
}
