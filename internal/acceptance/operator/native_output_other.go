//go:build !linux && !windows

package operator

import "os"

func newPlatformOutputAttempt(
	_ *os.File,
) (nativeLineAttempt, error) {
	return nil, ErrNativeOutputUnavailable
}
