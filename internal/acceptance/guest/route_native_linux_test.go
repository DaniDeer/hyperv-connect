//go:build linux

package guest

import (
	"bufio"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func requireGuestNativeRouteTable(t *testing.T) {
	t.Helper()

	if _, err := os.Stat(guestNativeRoutePath); err != nil {
		if errors.Is(err, os.ErrNotExist) ||
			errors.Is(err, os.ErrPermission) {
			t.Skipf("native Linux route table unavailable: %v", err)
		}

		t.Fatal(err)
	}
}

func TestGuestNativeRoutePlatformLinuxPathContract(t *testing.T) {
	if guestNativeRoutePath != "/proc/net/route" {
		t.Fatalf("unexpected native route path: %q", guestNativeRoutePath)
	}
}

func TestGuestNativeRoutePlatformLinuxOpen(t *testing.T) {
	requireGuestNativeRouteTable(t)

	resource, err := openNativeGuestRouteTable()

	if err != nil ||
		resource == nil {
		t.Fatalf("native route resource acquisition failed: %v", err)
	}

	defer func() {
		if err := resource.Close(); err != nil {
			t.Errorf("close native route test resource: %v", err)
		}
	}()

	header, err := bufio.NewReader(resource).ReadSlice('\n')

	if err != nil ||
		!strings.HasPrefix(string(header), "Iface") {
		t.Fatalf("unexpected native route header: %q, %v", header, err)
	}
}

func TestGuestNativeRoutePlatformLinuxObservation(t *testing.T) {
	requireGuestNativeRouteTable(t)

	observed, err := observeGuestRoutes(t.Context())
	if err != nil {
		t.Fatalf("native Linux route observation failed: %v", err)
	}

	// Do not assume a particular default gateway, interface
	// name, route count, or development network configuration.
	for _, route := range observed {
		if !route.valid() ||
			!route.destination.Addr().Is4() ||
			!route.gateway.Is4() {
			t.Fatalf("invalid native Linux route: %+v", route)
		}
	}

	t.Logf("observed %d native IPv4 routes", len(observed))
}

func TestGuestNativeRoutePlatformLinuxCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	observed, err := observeGuestRoutes(ctx)

	if observed != nil ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled native Linux route observation: %+v, %v", observed, err)
	}
}

func TestGuestNativeRoutePlatformLinuxMissingContext(t *testing.T) {
	var ctx context.Context

	observed, err := observeGuestRoutes(ctx)

	if observed != nil ||
		!errors.Is(err, errGuestRouteObservationUnavailable) {
		t.Fatalf("native Linux observation without context: %+v, %v", observed, err)
	}
}
