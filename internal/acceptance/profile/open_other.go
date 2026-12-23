//go:build !linux

package profile

import "os"

func openProfileFile(path string) (*os.File, error) {
	return os.Open(path) // #nosec G304 -- Explicit operator-selected profile.
}
