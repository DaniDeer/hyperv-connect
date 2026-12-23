package artifact

import (
	"errors"
	"io"
	"strings"
	"unicode"
)

const maxBuildMetadataBytes = 1024 * 1024

var (
	errInvalidBuildMetadata = errors.New(
		"artifact verification: invalid build metadata",
	)

	errBuildMetadataTooLarge = errors.New(
		"artifact verification: build metadata size limit exceeded",
	)

	errBuildMetadataReadFailure = errors.New(
		"artifact verification: build metadata read failed",
	)
)

// declaredBuildMetadata contains the structured
// declarations from the build metadata header.
//
// These values do not independently establish
// executable build identity.
type declaredBuildMetadata struct {
	sourceRevision string
	sourceTree     string
	sourceState    string
	target         string
	cgoEnabled     string
	goVersion      string
}

// readBuildMetadata reads bounded build metadata and
// extracts its required header declarations.
//
// No partial metadata is returned on failure.
func readBuildMetadata(
	reader io.Reader,
) (declaredBuildMetadata, error) {
	if reader == nil {
		return declaredBuildMetadata{}, errBuildMetadataReadFailure
	}

	data, err := io.ReadAll(
		io.LimitReader(reader, maxBuildMetadataBytes+1),
	)
	if err != nil {
		return declaredBuildMetadata{}, errBuildMetadataReadFailure
	}

	if len(data) > maxBuildMetadataBytes {
		return declaredBuildMetadata{}, errBuildMetadataTooLarge
	}

	return parseBuildMetadata(string(data))
}

// parseBuildMetadata separates required header
// declarations from descriptive package information.
func parseBuildMetadata(
	content string,
) (declaredBuildMetadata, error) {
	var metadata declaredBuildMetadata

	inDescription := false

	for content != "" {
		line, remaining, terminated := strings.Cut(content, "\n")

		if terminated {
			line = strings.TrimSuffix(line, "\r")
		}

		content = remaining

		switch line {
		case "":
			continue

		case "=== Module graph ===",
			"=== Host binary metadata ===":
			inDescription = true

			continue
		}

		field, value, err := buildMetadataDeclaration(
			&metadata,
			line,
		)
		if err != nil {
			return declaredBuildMetadata{}, err
		}

		if inDescription {
			if field != nil {
				return declaredBuildMetadata{}, errInvalidBuildMetadata
			}

			continue
		}

		if field == nil {
			if strings.HasPrefix(line, "Branch: ") ||
				strings.HasPrefix(line, "Build timestamp: ") {
				continue
			}

			return declaredBuildMetadata{}, errInvalidBuildMetadata
		}

		if *field != "" || !isBuildMetadataValue(value) {
			return declaredBuildMetadata{}, errInvalidBuildMetadata
		}

		*field = value
	}

	if metadata.sourceRevision == "" ||
		metadata.sourceTree == "" ||
		metadata.sourceState == "" ||
		metadata.target == "" ||
		metadata.cgoEnabled == "" ||
		metadata.goVersion == "" {
		return declaredBuildMetadata{}, errInvalidBuildMetadata
	}

	return metadata, nil
}

// buildMetadataDeclaration identifies a structured
// declaration without assigning its value.
func buildMetadataDeclaration(
	metadata *declaredBuildMetadata,
	line string,
) (*string, string, error) {
	if strings.HasPrefix(line, "go version ") {
		parts := strings.SplitN(line, " ", 5)

		if len(parts) != 4 ||
			!isBuildMetadataValue(parts[3]) {
			return nil, "", errInvalidBuildMetadata
		}

		return &metadata.goVersion, parts[2], nil
	}

	key, value, _ := strings.Cut(line, ": ")

	switch key {
	case "Source revision":
		return &metadata.sourceRevision, value, nil

	case "Source tree":
		return &metadata.sourceTree, value, nil

	case "Source state":
		return &metadata.sourceState, value, nil

	case "Target":
		return &metadata.target, value, nil

	case "CGO_ENABLED":
		return &metadata.cgoEnabled, value, nil

	default:
		return nil, "", nil
	}
}

// isBuildMetadataValue rejects empty structured values,
// whitespace, and control characters.
func isBuildMetadataValue(value string) bool {
	return value != "" &&
		strings.IndexFunc(value, func(character rune) bool {
			return unicode.IsSpace(character) ||
				unicode.IsControl(character)
		}) == -1
}
