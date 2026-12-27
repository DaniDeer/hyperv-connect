//go:build !linux && !windows

package operator

import "os"

func newPlatformInputAttempt(
	_ *os.File,
) (nativeByteAttempt, error) {
	return nil, ErrNativeInputUnavailable
}
