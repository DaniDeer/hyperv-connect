//go:build !linux

package guest

import "testing"

func TestGuestServiceExecutableNativePlatformRejection(t *testing.T) {
	actual, err := resolveGuestServiceExecutables(
		t.Context(),
	)

	assertGuestServiceExecutableFailure(
		t,
		actual,
		err,
		errUnsupportedGuestPlatform,
	)
}
