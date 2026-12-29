package guest

import (
	"context"
	"errors"
)

var errUnsupportedGuestPlatform = errors.New(
	"unsupported native guest platform",
)

// observeUnsupportedGuestRoutes rejects native guest routing
// observations on unsupported platforms without acquiring
// operating system resources.
func observeUnsupportedGuestRoutes(
	ctx context.Context,
) ([]guestRouteObservation, error) {
	var status error

	if ctx != nil {
		status = ctx.Err()
	}

	return nil, errors.Join(
		errGuestRouteObservationUnavailable,
		errUnsupportedGuestPlatform,
		status,
	)
}
