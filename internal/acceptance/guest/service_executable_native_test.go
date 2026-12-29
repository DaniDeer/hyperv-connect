package guest

import (
	"context"
	"errors"
	"testing"
)

func TestGuestServiceExecutableNativeUnsupported(t *testing.T) {
	actual, err := resolveUnsupportedGuestServiceExecutables(
		t.Context(),
	)

	assertGuestServiceExecutableFailure(
		t,
		actual,
		err,
		errUnsupportedGuestPlatform,
	)
}

func TestGuestServiceExecutableNativeUnsupportedCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	actual, err := resolveUnsupportedGuestServiceExecutables(ctx)

	assertGuestServiceExecutableFailure(
		t,
		actual,
		err,
		errUnsupportedGuestPlatform,
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("unsupported platform lost cancellation: %v", err)
	}
}

func TestGuestServiceExecutableNativeUnsupportedMissingContext(t *testing.T) {
	actual, err := resolveUnsupportedGuestServiceExecutables(
		nil, //nolint:staticcheck // Explicit invalid-context regression.
	)

	assertGuestServiceExecutableFailure(
		t,
		actual,
		err,
		errUnsupportedGuestPlatform,
	)
}
