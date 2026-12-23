package artifact

import (
	"errors"
	"io"
	"strings"
)

const (
	checksumManifestFilename   = "SHA256SUMS"
	maxChecksumManifestBytes   = 64 * 1024
	maxChecksumManifestEntries = 512
)

var (
	errInvalidChecksumManifest = errors.New(
		"artifact verification: invalid checksum manifest",
	)

	errChecksumManifestTooLarge = errors.New(
		"artifact verification: checksum manifest size limit exceeded",
	)

	errTooManyManifestEntries = errors.New(
		"artifact verification: checksum manifest entry limit exceeded",
	)

	errDuplicateManifestEntry = errors.New(
		"artifact verification: duplicate checksum manifest entry",
	)

	errManifestSelfReference = errors.New(
		"artifact verification: checksum manifest self-reference",
	)

	errManifestReadFailure = errors.New(
		"artifact verification: checksum manifest read failed",
	)
)

// readChecksumManifest validates a bounded checksum
// manifest and preserves entry order.
//
// LF and CRLF line endings are supported. A final entry
// does not require a terminating newline.
//
// No partial manifest is returned on failure.
func readChecksumManifest(reader io.Reader) ([]manifestEntry, error) {
	if reader == nil {
		return nil, errManifestReadFailure
	}

	data, err := io.ReadAll(
		io.LimitReader(reader, maxChecksumManifestBytes+1),
	)
	if err != nil {
		return nil, errManifestReadFailure
	}

	if len(data) > maxChecksumManifestBytes {
		return nil, errChecksumManifestTooLarge
	}

	if len(data) == 0 {
		return nil, errInvalidChecksumManifest
	}

	var entries []manifestEntry

	seen := make(map[string]struct{})

	content := string(data)

	for content != "" {
		if len(entries) == maxChecksumManifestEntries {
			return nil, errTooManyManifestEntries
		}

		line, remaining, terminated := strings.Cut(content, "\n")

		if terminated {
			line = strings.TrimSuffix(line, "\r")
		}

		entry, err := parseManifestEntry(line)
		if err != nil {
			return nil, errInvalidChecksumManifest
		}

		if strings.EqualFold(entry.filename, checksumManifestFilename) {
			return nil, errManifestSelfReference
		}

		key := strings.ToLower(entry.filename)

		if _, exists := seen[key]; exists {
			return nil, errDuplicateManifestEntry
		}

		seen[key] = struct{}{}

		entries = append(entries, entry)

		content = remaining
	}

	return entries, nil
}
