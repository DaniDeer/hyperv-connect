//go:build !linux

package guest

import "context"

// observeGuestRoutes rejects native guest routing
// observations outside the supported Linux platform.
func observeGuestRoutes(
	ctx context.Context,
) ([]guestRouteObservation, error) {
	return observeUnsupportedGuestRoutes(ctx)
}
