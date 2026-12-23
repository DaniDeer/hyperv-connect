package artifact

import (
	"debug/buildinfo"
	"errors"
	"io"
	"runtime/debug"
)

var errEmbeddedBuildMetadataUnavailable = errors.New(
	"artifact verification: embedded Go build metadata unavailable",
)

// readEmbeddedBuildMetadata extracts the Go build metadata
// from an executable artifact.
//
// It does not validate the executable role or declared
// build identity and does not acquire reader ownership.
func readEmbeddedBuildMetadata(
	reader io.ReaderAt,
) (*debug.BuildInfo, error) {
	if reader == nil {
		return nil, errEmbeddedBuildMetadataUnavailable
	}

	metadata, err := buildinfo.Read(reader)
	if err != nil {
		return nil, errEmbeddedBuildMetadataUnavailable
	}

	return metadata, nil
}
