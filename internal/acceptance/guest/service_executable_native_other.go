//go:build !linux

package guest

import "context"

func resolveGuestServiceExecutables(
	ctx context.Context,
) (guestServiceExecutables, error) {
	return resolveUnsupportedGuestServiceExecutables(ctx)
}
