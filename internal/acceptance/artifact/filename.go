// Package artifact verifies native acceptance artifact integrity
// and build source identity.
package artifact

import "strings"

const maxArtifactFilenameBytes = 255

// isValidArtifactFilename reports whether a manifest entry
// contains a safe, portable local artifact filename.
//
// The filename contract is independent of the current
// operating system and conservatively rejects Windows
// device names.
func isValidArtifactFilename(name string) bool {
	if len(name) == 0 ||
		len(name) > maxArtifactFilenameBytes ||
		!isASCIIAlphanumeric(name[0]) ||
		name[len(name)-1] == '.' {
		return false
	}

	for i := 1; i < len(name); i++ {
		character := name[i]

		if !isASCIIAlphanumeric(character) &&
			character != '.' &&
			character != '-' &&
			character != '_' {
			return false
		}
	}

	stem, _, _ := strings.Cut(name, ".")
	stem = strings.ToUpper(stem)

	switch stem {
	case "CON", "PRN", "AUX", "NUL":
		return false
	}

	if len(stem) == 4 &&
		stem[3] >= '0' &&
		stem[3] <= '9' &&
		(stem[:3] == "COM" || stem[:3] == "LPT") {
		return false
	}

	return true
}

// isASCIIAlphanumeric reports whether a byte is an
// ASCII letter or decimal digit.
func isASCIIAlphanumeric(character byte) bool {
	return character >= 'a' && character <= 'z' ||
		character >= 'A' && character <= 'Z' ||
		character >= '0' && character <= '9'
}
