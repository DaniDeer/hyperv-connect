package guest

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"testing"
	"time"
)

func TestGuestNetworkPreflightContextOwnership(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	ctx, cancel := context.WithTimeout(
		t.Context(),
		time.Minute,
	)
	defer cancel()

	ops := f.operations()

	observeInterface := ops.observeInterface
	observeRoutes := ops.observeRoutes

	ops.observeInterface = func(
		observedContext context.Context,
		name string,
	) (guestInterfaceObservation, error) {
		if observedContext != ctx {
			t.Fatal("interface observation received unrelated context")
		}

		return observeInterface(observedContext, name)
	}

	ops.observeRoutes = func(
		observedContext context.Context,
	) ([]guestRouteObservation, error) {
		if observedContext != ctx {
			t.Fatal("route observation received unrelated context")
		}

		return observeRoutes(observedContext)
	}

	err := validateGuestNetworkWith(
		ctx,
		f.settings,
		f.platform,
		ops,
	)

	if err != nil ||
		!slices.Equal(f.calls, []string{"interface", "routes"}) {
		t.Fatalf("incorrect context binding: calls=%v, err=%v", f.calls, err)
	}
}

func TestGuestNetworkPreflightInterfaceCombinedFailure(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.interfaceError = errGuestNetworkPreflightTestFailure
	f.afterInterface = cancel

	err := f.run(ctx)

	assertGuestNetworkPreflightFailure(
		t,
		err,
		errGuestInterfaceUnavailable,
		errGuestNetworkPreflightTestFailure,
		context.Canceled,
	)

	if !slices.Equal(f.calls, []string{"interface"}) {
		t.Fatalf("combined interface failure continued: %v", f.calls)
	}
}

func TestGuestNetworkPreflightExpiredDeadline(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	err := f.run(ctx)

	assertGuestNetworkPreflightFailure(
		t,
		err,
		context.DeadlineExceeded,
	)

	if len(f.calls) != 0 {
		t.Fatalf("expired preflight performed observations: %v", f.calls)
	}
}

func TestGuestNetworkPreflightUnsupportedCancellation(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	f.platform = "windows"

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := f.run(ctx)

	assertGuestNetworkPreflightFailure(
		t,
		err,
		errUnsupportedGuestPlatform,
		context.Canceled,
	)

	if len(f.calls) != 0 {
		t.Fatalf("unsupported cancelled preflight performed observations: %v", f.calls)
	}
}

func TestGuestNetworkPreflightObservationIsolation(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	originalSettings := f.settings

	originalAddresses := slices.Clone(
		f.interfaceObservation.addresses,
	)

	originalRoutes := slices.Clone(
		f.routeObservation,
	)

	err := f.run(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if f.settings != originalSettings ||
		!slices.Equal(
			f.interfaceObservation.addresses,
			originalAddresses,
		) ||
		!slices.Equal(
			f.routeObservation,
			originalRoutes,
		) {
		t.Fatal("preflight modified observed network or profile settings")
	}
}

func TestGuestNetworkPreflightNativeInvalidInterface(t *testing.T) {
	settings := guestInterfaceTestSettings()
	settings.Interface = ""

	err := validateGuestNetwork(
		t.Context(),
		settings,
	)

	expected := errGuestInterfaceUnavailable

	if runtime.GOOS != "linux" {
		expected = errUnsupportedGuestPlatform
	}

	assertGuestNetworkPreflightFailure(
		t,
		err,
		expected,
	)
}

// TestGuestNetworkPreflightNativeExistingRoute uses an
// already configured local Linux route as a read-only test
// fixture. It does not configure networking or send traffic.
//
// Runtime Hyper-V acceptance remains a separate requirement.
func TestGuestNetworkPreflightNativeExistingRoute(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native Linux network fixture required")
	}

	routes, err := observeGuestRoutes(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	for _, route := range routes {
		if route.destination.Bits() != 0 ||
			!route.active ||
			!route.viaGateway ||
			route.rejected {
			continue
		}

		observed, err := observeGuestInterface(
			t.Context(),
			route.interfaceName,
		)
		if err != nil {
			continue
		}

		for _, prefix := range observed.addresses {
			address := prefix.Addr()

			if !address.Is4() ||
				address.IsUnspecified() ||
				address.IsMulticast() ||
				address == route.gateway ||
				!prefix.Contains(route.gateway) {
				continue
			}

			settings := guestInterfaceTestSettings()

			settings.Interface = route.interfaceName
			settings.Address = prefix
			settings.Gateway.Address = route.gateway

			err := validateGuestNetwork(
				t.Context(),
				settings,
			)
			if err != nil {
				t.Fatalf("native network preflight failed: %v", err)
			}

			t.Log("native interface and default route verified")

			return
		}
	}

	t.Skip("no compatible native IPv4 default route fixture available")
}

func TestGuestNetworkPreflightStatusPreservesErrors(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := guestNetworkPreflightStatus(
		ctx,
		errGuestNetworkPreflightTestFailure,
	)

	if !errors.Is(err, errGuestNetworkPreflightUnavailable) ||
		!errors.Is(err, errGuestNetworkPreflightTestFailure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("guest network status discarded failure: %v", err)
	}
}
