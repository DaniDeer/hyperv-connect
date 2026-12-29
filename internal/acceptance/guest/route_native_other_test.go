//go:build !linux

package guest

import (
	"context"
	"errors"
	"testing"
)

func TestGuestNativeRoutePlatformNonLinuxBinding(t *testing.T) {
	observed, err := observeGuestRoutes(t.Context())

	if observed != nil ||
		!errors.Is(err, errUnsupportedGuestPlatform) ||
		!errors.Is(err, errGuestRouteObservationUnavailable) {
		t.Fatalf("unsupported native route binding: %+v, %v", observed, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	observed, err = observeGuestRoutes(ctx)

	if observed != nil ||
		!errors.Is(err, errUnsupportedGuestPlatform) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled unsupported native binding: %+v, %v", observed, err)
	}
}
