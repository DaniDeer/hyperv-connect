//go:build !linux

package evidence

import "os"

func openEvidenceReadOnly(path string) (*os.File, error) {
	// #nosec G304 G703 -- Validated acceptance evidence destination.
	return os.Open(path)
}
