package guest

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

var errGuestNetworkPreflightTestFailure = errors.New(
	"guest network observation failed",
)

type guestNetworkPreflightTestFixture struct {
	settings             profile.GuestNetworkProfile
	platform             string
	interfaceObservation guestInterfaceObservation
	routeObservation     []guestRouteObservation
	interfaceError       error
	routeError           error
	afterInterface       func()
	afterRoutes          func()
	calls                []string
	interfaceName        string
}

func newGuestNetworkPreflightTestFixture() *guestNetworkPreflightTestFixture {
	return &guestNetworkPreflightTestFixture{
		settings:             guestInterfaceTestSettings(),
		platform:             "linux",
		interfaceObservation: guestInterfaceTestObservation(),
		routeObservation: []guestRouteObservation{
			guestRouteTestObservation(),
		},
	}
}

func (f *guestNetworkPreflightTestFixture) operations() guestNetworkPreflightOperations {
	return guestNetworkPreflightOperations{
		observeInterface: func(
			_ context.Context,
			name string,
		) (guestInterfaceObservation, error) {
			f.calls = append(f.calls, "interface")
			f.interfaceName = name

			if f.afterInterface != nil {
				f.afterInterface()
			}

			return f.interfaceObservation, f.interfaceError
		},

		observeRoutes: func(
			_ context.Context,
		) ([]guestRouteObservation, error) {
			f.calls = append(f.calls, "routes")

			if f.afterRoutes != nil {
				f.afterRoutes()
			}

			return f.routeObservation, f.routeError
		},
	}
}

func (f *guestNetworkPreflightTestFixture) run(
	ctx context.Context,
) error {
	return validateGuestNetworkWith(
		ctx,
		f.settings,
		f.platform,
		f.operations(),
	)
}

func assertGuestNetworkPreflightFailure(
	t *testing.T,
	err error,
	expected ...error,
) {
	t.Helper()

	if !errors.Is(err, errGuestNetworkPreflightUnavailable) {
		t.Fatalf("missing guest network preflight failure: %v", err)
	}

	for _, target := range expected {
		if !errors.Is(err, target) {
			t.Fatalf("missing underlying preflight failure %v in %v", target, err)
		}
	}
}

func TestGuestNetworkPreflightValid(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	err := f.run(t.Context())

	if err != nil ||
		!slices.Equal(
			f.calls,
			[]string{"interface", "routes"},
		) ||
		f.interfaceName != f.settings.Interface {
		t.Fatalf("guest network preflight: calls=%v, err=%v", f.calls, err)
	}
}

func TestGuestNetworkPreflightInterfaceObservationFailure(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	f.interfaceError = errGuestNetworkPreflightTestFailure

	err := f.run(t.Context())

	assertGuestNetworkPreflightFailure(
		t,
		err,
		errGuestInterfaceUnavailable,
		errGuestNetworkPreflightTestFailure,
	)

	if !slices.Equal(f.calls, []string{"interface"}) {
		t.Fatalf("preflight continued after interface observation failure: %v", f.calls)
	}
}

func TestGuestNetworkPreflightMissingInterface(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	f.interfaceObservation = guestInterfaceObservation{}

	err := f.run(t.Context())

	assertGuestNetworkPreflightFailure(
		t,
		err,
		errGuestInterfaceUnavailable,
	)

	if !slices.Equal(f.calls, []string{"interface"}) {
		t.Fatalf("preflight continued after missing interface: %v", f.calls)
	}
}

func TestGuestNetworkPreflightMissingAddress(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	f.interfaceObservation.addresses = nil

	err := f.run(t.Context())

	assertGuestNetworkPreflightFailure(
		t,
		err,
		errGuestAddressUnavailable,
	)

	if !slices.Equal(f.calls, []string{"interface"}) {
		t.Fatalf("preflight continued after missing address: %v", f.calls)
	}
}

func TestGuestNetworkPreflightWrongPrefix(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	f.interfaceObservation.addresses = []netip.Prefix{
		netip.MustParsePrefix("192.168.127.2/25"),
	}

	err := f.run(t.Context())

	assertGuestNetworkPreflightFailure(
		t,
		err,
		errGuestAddressUnavailable,
	)

	if !slices.Equal(f.calls, []string{"interface"}) {
		t.Fatalf("preflight continued after incorrect prefix: %v", f.calls)
	}
}

func TestGuestNetworkPreflightRouteObservationFailure(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	f.routeError = errGuestNetworkPreflightTestFailure

	err := f.run(t.Context())

	assertGuestNetworkPreflightFailure(
		t,
		err,
		errGuestRouteObservationUnavailable,
		errGuestNetworkPreflightTestFailure,
	)

	if !slices.Equal(f.calls, []string{"interface", "routes"}) {
		t.Fatalf("unexpected route observation sequence: %v", f.calls)
	}
}

func TestGuestNetworkPreflightMissingDefaultRoute(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	f.routeObservation = nil

	err := f.run(t.Context())

	assertGuestNetworkPreflightFailure(
		t,
		err,
		errGuestDefaultRouteUnavailable,
	)

	if !slices.Equal(f.calls, []string{"interface", "routes"}) {
		t.Fatalf("unexpected missing route sequence: %v", f.calls)
	}
}

func TestGuestNetworkPreflightWrongGateway(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	f.routeObservation[0].gateway = netip.MustParseAddr(
		"192.168.127.254",
	)

	err := f.run(t.Context())

	assertGuestNetworkPreflightFailure(
		t,
		err,
		errGuestDefaultRouteUnavailable,
	)

	if !slices.Equal(f.calls, []string{"interface", "routes"}) {
		t.Fatalf("unexpected wrong gateway sequence: %v", f.calls)
	}
}

func TestGuestNetworkPreflightMalformedRoute(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	f.routeObservation = append(
		f.routeObservation,
		guestRouteObservation{},
	)

	err := f.run(t.Context())

	assertGuestNetworkPreflightFailure(
		t,
		err,
		errGuestRouteObservationUnavailable,
	)

	if !slices.Equal(f.calls, []string{"interface", "routes"}) {
		t.Fatalf("unexpected malformed route sequence: %v", f.calls)
	}
}

func TestGuestNetworkPreflightInvalidInterfaceSettings(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	f.settings.Address = netip.Prefix{}

	err := f.run(t.Context())

	assertGuestNetworkPreflightFailure(
		t,
		err,
		errInvalidGuestInterfaceSettings,
	)

	if !slices.Equal(f.calls, []string{"interface"}) {
		t.Fatalf("preflight continued after invalid interface settings: %v", f.calls)
	}
}

func TestGuestNetworkPreflightInvalidRouteSettings(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	f.settings.Gateway.Address = netip.Addr{}

	err := f.run(t.Context())

	assertGuestNetworkPreflightFailure(
		t,
		err,
		errInvalidGuestRouteSettings,
	)

	if !slices.Equal(f.calls, []string{"interface", "routes"}) {
		t.Fatalf("unexpected invalid route settings sequence: %v", f.calls)
	}
}

func TestGuestNetworkPreflightCancelledBeforeStart(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := f.run(ctx)

	assertGuestNetworkPreflightFailure(
		t,
		err,
		context.Canceled,
	)

	if len(f.calls) != 0 {
		t.Fatalf("cancelled preflight executed observations: %v", f.calls)
	}
}

func TestGuestNetworkPreflightCancelledAfterInterface(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.afterInterface = cancel

	err := f.run(ctx)

	assertGuestNetworkPreflightFailure(
		t,
		err,
		context.Canceled,
	)

	if !slices.Equal(f.calls, []string{"interface"}) {
		t.Fatalf("cancelled preflight executed route observation: %v", f.calls)
	}
}

func TestGuestNetworkPreflightCancelledAfterRoutes(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.afterRoutes = cancel

	err := f.run(ctx)

	assertGuestNetworkPreflightFailure(
		t,
		err,
		context.Canceled,
	)

	if !slices.Equal(f.calls, []string{"interface", "routes"}) {
		t.Fatalf("unexpected cancelled route sequence: %v", f.calls)
	}
}

func TestGuestNetworkPreflightCombinedFailure(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.routeError = errGuestNetworkPreflightTestFailure
	f.afterRoutes = cancel

	err := f.run(ctx)

	assertGuestNetworkPreflightFailure(
		t,
		err,
		errGuestRouteObservationUnavailable,
		errGuestNetworkPreflightTestFailure,
		context.Canceled,
	)

	if !slices.Equal(f.calls, []string{"interface", "routes"}) {
		t.Fatalf("unexpected combined failure sequence: %v", f.calls)
	}
}

func TestGuestNetworkPreflightUnsupportedPlatform(t *testing.T) {
	for _, platform := range []string{
		"",
		"windows",
		"darwin",
		"freebsd",
	} {
		f := newGuestNetworkPreflightTestFixture()
		f.platform = platform

		err := f.run(t.Context())

		assertGuestNetworkPreflightFailure(
			t,
			err,
			errUnsupportedGuestPlatform,
		)

		if len(f.calls) != 0 {
			t.Fatalf(
				"unsupported platform %q performed observations: %v",
				platform,
				f.calls,
			)
		}
	}
}

func TestGuestNetworkPreflightInvalidDependencies(t *testing.T) {
	f := newGuestNetworkPreflightTestFixture()

	var missingContext context.Context

	cases := []struct {
		name string
		ctx  context.Context
		ops  guestNetworkPreflightOperations
	}{
		{
			name: "missing context",
			ctx:  missingContext,
			ops:  f.operations(),
		},
		{
			name: "missing interface observer",
			ctx:  t.Context(),
			ops: guestNetworkPreflightOperations{
				observeRoutes: f.operations().observeRoutes,
			},
		},
		{
			name: "missing route observer",
			ctx:  t.Context(),
			ops: guestNetworkPreflightOperations{
				observeInterface: f.operations().observeInterface,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateGuestNetworkWith(
				tc.ctx,
				f.settings,
				f.platform,
				tc.ops,
			)

			assertGuestNetworkPreflightFailure(t, err)

			if len(f.calls) != 0 {
				t.Fatalf("invalid dependencies executed observations: %v", f.calls)
			}
		})
	}
}

func TestGuestNetworkPreflightNativeCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := validateGuestNetwork(
		ctx,
		guestInterfaceTestSettings(),
	)

	assertGuestNetworkPreflightFailure(
		t,
		err,
		context.Canceled,
	)
}
