package guest

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
)

func TestGuestDHCPRecoveryInterruptedWithoutLease(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()
	fixture.interfaceObservation.addresses = nil
	fixture.routeObservation = nil

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	probes := 0

	observe := bindGuestDHCPRecoveryObservation(
		fixture.settings,
		networkprobe.GatewayHTTPUnavailable,
		fixture.operations(),
		func(
			context.Context,
			networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			probes++
			return 0, syscall.EADDRNOTAVAIL
		},
	)

	err := waitForNativeGuestGatewayRecoveryWith(
		ctx,
		fixture.settings,
		networkprobe.GatewayHTTPUnavailable,
		observe,
		func(context.Context, time.Duration) error {
			t.Fatal("confirmed address loss must not require retry")
			return nil
		},
	)

	if err != nil || probes != 0 {
		t.Fatalf("confirmed DHCP loss not accepted: probes=%d err=%v",
			probes, err)
	}

	if !slices.Equal(fixture.calls, []string{"interface"}) {
		t.Fatalf("incorrect interruption observations: %v", fixture.calls)
	}
}

func TestGuestDHCPRecoveryRestorationWaitsForLease(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()
	fixture.interfaceObservation.addresses = nil
	fixture.routeObservation = nil

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	waits := 0
	probes := 0

	observe := bindGuestDHCPRecoveryObservation(
		fixture.settings,
		networkprobe.GatewayHTTPReachable,
		fixture.operations(),
		func(
			execution context.Context,
			settings networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			probes++

			if waits != 2 {
				t.Error("HTTP attempted before complete DHCP restoration")
			}

			if settings.Source != fixture.settings.Address.Addr() ||
				settings.Gateway != fixture.settings.Gateway.Address {
				t.Fatal("recovery endpoint identity changed")
			}

			deadline, ok := execution.Deadline()
			if !ok || time.Until(deadline) > guestGatewayRecoveryProbeTimeout {
				t.Fatal("unbounded recovery attempt")
			}

			return networkprobe.GatewayHTTPReachable, nil
		},
	)

	err := waitForNativeGuestGatewayRecoveryWith(
		ctx,
		fixture.settings,
		networkprobe.GatewayHTTPReachable,
		observe,
		func(
			_ context.Context,
			duration time.Duration,
		) error {
			if duration != guestGatewayRecoveryRetryDelay {
				t.Fatal("recovery retry interval changed")
			}

			waits++

			switch waits {
			case 1:
				fixture.interfaceObservation.addresses =
					[]netip.Prefix{fixture.settings.Address}

			case 2:
				fixture.routeObservation =
					[]guestRouteObservation{guestRouteTestObservation()}

			default:
				return errors.New("unexpected additional recovery retry")
			}

			return nil
		},
	)

	if err != nil || waits != 2 || probes != 1 {
		t.Fatalf("restoration accepted prematurely: waits=%d probes=%d err=%v",
			waits, probes, err)
	}
}

func TestGuestDHCPRecoveryMissingRouteIsNotInterruption(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()
	fixture.routeObservation = nil

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	waits := 0
	probes := 0

	observe := bindGuestDHCPRecoveryObservation(
		fixture.settings,
		networkprobe.GatewayHTTPUnavailable,
		fixture.operations(),
		func(
			context.Context,
			networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			probes++

			if probes == 1 {
				return networkprobe.GatewayHTTPReachable, nil
			}

			return networkprobe.GatewayHTTPUnavailable, nil
		},
	)

	err := waitForNativeGuestGatewayRecoveryWith(
		ctx,
		fixture.settings,
		networkprobe.GatewayHTTPUnavailable,
		observe,
		func(context.Context, time.Duration) error {
			waits++

			if waits > 1 {
				return errors.New("unexpected additional interruption retry")
			}

			return nil
		},
	)

	if err != nil || waits != 1 || probes != 2 {
		t.Fatalf("incorrect interruption: waits=%d probes=%d err=%v",
			waits, probes, err)
	}

	if !slices.Equal(fixture.calls, []string{"interface", "interface"}) {
		t.Fatalf("independent source observation missing: %v", fixture.calls)
	}
}

func TestGuestDHCPRecoveryInitialRequiresActiveNetwork(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()
	fixture.routeObservation = nil

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	probes := 0

	observe := bindGuestDHCPRecoveryObservation(
		fixture.settings,
		networkprobe.GatewayHTTPReachable,
		fixture.operations(),
		func(
			context.Context,
			networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			probes++
			return networkprobe.GatewayHTTPReachable, nil
		},
	)

	err := verifyNativeGuestGatewayRecoveryInitialWith(
		ctx,
		fixture.settings,
		observe,
	)

	if !errors.Is(err, errGuestNativeGatewayRecovery) || probes != 0 {
		t.Fatalf("incomplete initial network accepted: probes=%d err=%v",
			probes, err)
	}
}

func TestGuestDHCPRecoveryRejectsObservationFailure(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()

	failure := errors.New("interface observation failed")
	fixture.interfaceError = failure

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	probes := 0

	observe := bindGuestDHCPRecoveryObservation(
		fixture.settings,
		networkprobe.GatewayHTTPUnavailable,
		fixture.operations(),
		func(
			context.Context,
			networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			probes++
			return networkprobe.GatewayHTTPUnavailable, nil
		},
	)

	err := waitForNativeGuestGatewayRecoveryWith(
		ctx,
		fixture.settings,
		networkprobe.GatewayHTTPUnavailable,
		observe,
		func(context.Context, time.Duration) error {
			t.Fatal("operational observation failure retried")
			return nil
		},
	)

	if !errors.Is(err, failure) || probes != 0 {
		t.Fatalf("observation failure concealed: probes=%d err=%v",
			probes, err)
	}
}

func TestGuestDHCPRecoveryPreservesSocketFailure(t *testing.T) {
	fixture := newGuestNetworkPreflightTestFixture()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	observe := bindGuestDHCPRecoveryObservation(
		fixture.settings,
		networkprobe.GatewayHTTPUnavailable,
		fixture.operations(),
		func(
			context.Context,
			networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			return 0, syscall.EADDRNOTAVAIL
		},
	)

	err := waitForNativeGuestGatewayRecoveryWith(
		ctx,
		fixture.settings,
		networkprobe.GatewayHTTPUnavailable,
		observe,
		func(context.Context, time.Duration) error {
			t.Fatal("unconfirmed socket failure retried")
			return nil
		},
	)

	if !errors.Is(err, errGuestNativeGatewayRecovery) ||
		!errors.Is(err, syscall.EADDRNOTAVAIL) {
		t.Fatalf("unconfirmed socket failure concealed: %v", err)
	}
}
