package guest

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"
)

func TestGuestNativeRoutePlatformUnsupportedExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	observed, err := observeUnsupportedGuestRoutes(ctx)

	if observed != nil ||
		!errors.Is(err, errUnsupportedGuestPlatform) ||
		!errors.Is(err, errGuestRouteObservationUnavailable) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired unsupported platform observation: %+v, %v", observed, err)
	}
}

func TestGuestNativeRoutePlatformNativeExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	observed, err := observeGuestRoutes(ctx)

	if observed != nil ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired native route observation: %+v, %v", observed, err)
	}

	if runtime.GOOS != "linux" &&
		!errors.Is(err, errUnsupportedGuestPlatform) {
		t.Fatalf("unsupported native platform not rejected: %v", err)
	}
}
