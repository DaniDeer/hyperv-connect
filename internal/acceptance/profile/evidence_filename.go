package profile

// ValidEvidenceFilename reports whether a filename satisfies the
// existing portable acceptance profile filename contract.
func ValidEvidenceFilename(filename string) bool {
	return validLocalFilename(filename)
}
