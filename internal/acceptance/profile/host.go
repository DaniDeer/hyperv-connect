package profile

import (
	"encoding/hex"
	"fmt"
	"strings"
	"unicode"
)

// HostProfile contains host acceptance configuration values.
type HostProfile struct {
	ArtifactDirectory string
	ExpectedRevision  string
	ProductionConfig  string
	Evidence          HostEvidenceProfile
}

// HostEvidenceProfile contains host evidence filenames.
type HostEvidenceProfile struct {
	ConsoleLog string
	FileLog    string
}

var (
	errHostFields = fmt.Errorf(
		"%w: missing host settings",
		ErrInvalidProfile,
	)

	errProfileDirectory = fmt.Errorf(
		"%w: invalid profile directory",
		ErrInvalidProfile,
	)

	errProfileRevision = fmt.Errorf(
		"%w: invalid expected source revision",
		ErrInvalidProfile,
	)

	errHostFilename = fmt.Errorf(
		"%w: invalid host filename",
		ErrInvalidProfile,
	)

	errHostCollision = fmt.Errorf(
		"%w: conflicting host filenames",
		ErrInvalidProfile,
	)
)

// validateHostProfile validates host settings without filesystem access.
func validateHostProfile(declared *declaredHost) (HostProfile, error) {
	if declared == nil || declared.Evidence == nil {
		return HostProfile{}, errHostFields
	}

	directory := string(declared.ArtifactDirectory)
	if !validDirectorySetting(directory) {
		return HostProfile{}, errProfileDirectory
	}

	revision, ok := normalizeRevision(string(declared.ExpectedRevision))
	if !ok {
		return HostProfile{}, errProfileRevision
	}

	config := string(declared.ProductionConfig)
	console := string(declared.Evidence.ConsoleLog)
	file := string(declared.Evidence.FileLog)

	names := []string{
		config,
		console,
		file,
		console + ".exit.json",
		console + ".observer.ready",
	}

	for _, name := range names {
		if !validLocalFilename(name) {
			return HostProfile{}, errHostFilename
		}
	}

	seen := map[string]struct{}{
		"sha256sums":                            {},
		"build-info.txt":                        {},
		"host-regression.tap":                   {},
		"host-acceptance.tap":                   {},
		"hyperv-connect-host.exe":               {},
		"hyperv-connect-host.test.exe":          {},
		"hyperv-connect-gateway.test.exe":       {},
		"hyperv-connect-dependencylog.test.exe": {},
		"hyperv-connect-acceptance.exe":         {},
	}

	for _, name := range names {
		normalized := strings.ToLower(name)

		if _, exists := seen[normalized]; exists {
			return HostProfile{}, errHostCollision
		}

		seen[normalized] = struct{}{}
	}

	return HostProfile{
		ArtifactDirectory: directory,
		ExpectedRevision:  revision,
		ProductionConfig:  config,
		Evidence: HostEvidenceProfile{
			ConsoleLog: console,
			FileLog:    file,
		},
	}, nil
}

// validDirectorySetting checks a directory declaration without resolving it.
func validDirectorySetting(value string) bool {
	return strings.TrimSpace(value) != "" &&
		strings.IndexFunc(value, unicode.IsControl) == -1
}

// normalizeRevision validates and canonicalizes a complete Git SHA-1.
func normalizeRevision(value string) (string, bool) {
	if len(value) != 40 {
		return "", false
	}

	if _, err := hex.DecodeString(value); err != nil {
		return "", false
	}

	return strings.ToLower(value), true
}

// validLocalFilename enforces the Windows-compatible local filename contract.
func validLocalFilename(value string) bool {
	if len(value) == 0 ||
		len(value) > 255 ||
		strings.HasSuffix(value, ".") {
		return false
	}

	for i := 0; i < len(value); i++ {
		character := value[i]

		if asciiAlphanumeric(character) {
			continue
		}

		if i == 0 {
			return false
		}

		switch character {
		case '.', '_', '-':
		default:
			return false
		}
	}

	base, _, _ := strings.Cut(strings.ToUpper(value), ".")

	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return false
	}

	if len(base) == 4 &&
		(strings.HasPrefix(base, "COM") ||
			strings.HasPrefix(base, "LPT")) &&
		base[3] >= '0' && base[3] <= '9' {
		return false
	}

	return true
}

func asciiAlphanumeric(value byte) bool {
	return value >= 'a' && value <= 'z' ||
		value >= 'A' && value <= 'Z' ||
		value >= '0' && value <= '9'
}
