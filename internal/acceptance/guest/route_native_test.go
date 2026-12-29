package guest

import (
	"context"
	"errors"
	"testing"
)

func TestGuestNativeRoutePlatformUnsupported(t *testing.T) {
	observed, err := observeUnsupportedGuestRoutes(
		t.Context(),
	)

	if observed != nil ||
		!errors.Is(err, errUnsupportedGuestPlatform) ||
		!errors.Is(err, errGuestRouteObservationUnavailable) {
		t.Fatalf("unsupported platform result: %+v, %v", observed, err)
	}
}

func TestGuestNativeRoutePlatformUnsupportedCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	observed, err := observeUnsupportedGuestRoutes(ctx)

	if observed != nil ||
		!errors.Is(err, errUnsupportedGuestPlatform) ||
		!errors.Is(err, errGuestRouteObservationUnavailable) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled unsupported platform result: %+v, %v", observed, err)
	}
}

func TestGuestNativeRoutePlatformUnsupportedMissingContext(t *testing.T) {
	var ctx context.Context

	observed, err := observeUnsupportedGuestRoutes(ctx)

	if observed != nil ||
		!errors.Is(err, errUnsupportedGuestPlatform) ||
		!errors.Is(err, errGuestRouteObservationUnavailable) {
		t.Fatalf("unsupported platform without context: %+v, %v", observed, err)
	}
}
