package guest

import (
	"context"
	"errors"
)

// resolveUnsupportedGuestServiceExecutables rejects native
// service executable resolution on unsupported platforms.
func resolveUnsupportedGuestServiceExecutables(
	ctx context.Context,
) (guestServiceExecutables, error) {
	var status error

	if ctx != nil {
		status = ctx.Err()
	}

	return guestServiceExecutables{}, errors.Join(
		errGuestServiceExecutablesUnavailable,
		errUnsupportedGuestPlatform,
		status,
	)
}
