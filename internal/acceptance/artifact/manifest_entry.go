package artifact

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
)

const (
	manifestDigestHexLength   = sha256.Size * 2
	manifestEntryPrefixLength = manifestDigestHexLength + 2
	maxManifestEntryBytes     = manifestEntryPrefixLength +
		maxArtifactFilenameBytes
)

var errInvalidManifestEntry = errors.New(
	"artifact verification: invalid checksum manifest entry",
)

// manifestEntry contains one validated artifact filename
// and its expected SHA-256 digest.
type manifestEntry struct {
	filename string
	digest   [sha256.Size]byte
}

// parseManifestEntry decodes one checksum manifest line.
//
// Both conventional text and binary checksum markers
// are supported.
//
// No partial entry is returned on failure.
func parseManifestEntry(line string) (manifestEntry, error) {
	if len(line) <= manifestEntryPrefixLength ||
		len(line) > maxManifestEntryBytes {
		return manifestEntry{}, errInvalidManifestEntry
	}

	if line[manifestDigestHexLength] != ' ' ||
		(line[manifestDigestHexLength+1] != ' ' &&
			line[manifestDigestHexLength+1] != '*') {
		return manifestEntry{}, errInvalidManifestEntry
	}

	filename := line[manifestEntryPrefixLength:]

	if !isValidArtifactFilename(filename) {
		return manifestEntry{}, errInvalidManifestEntry
	}

	entry := manifestEntry{
		filename: filename,
	}

	if _, err := hex.Decode(
		entry.digest[:],
		[]byte(line[:manifestDigestHexLength]),
	); err != nil {
		return manifestEntry{}, errInvalidManifestEntry
	}

	return entry, nil
}
