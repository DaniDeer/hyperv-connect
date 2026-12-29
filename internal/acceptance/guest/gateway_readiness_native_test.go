package guest

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func guestGatewayNativeReadinessTestNetwork() profile.GuestNetworkProfile {
	return profile.GuestNetworkProfile{
		Interface: "tap0",
		Address:   netip.MustParsePrefix("192.168.127.2/24"),
		Gateway: profile.GuestGatewayProfile{
			Address: netip.MustParseAddr("192.168.127.1"),
			Name:    "gateway.hyperv-connect.test",
		},
	}
}

func guestGatewayNativeReadinessRejectExecution(
	t *testing.T,
) *guestServiceLifecycle {
	t.Helper()

	return &guestServiceLifecycle{
		owned: true,
		execute: func(
			context.Context,
			guestServiceOperation,
		) (guestServiceState, error) {
			t.Fatal("unexpected native readiness service execution")

			return guestServiceState{}, nil
		},
	}
}

func guestGatewayNativeReadinessRejectHTTP(
	t *testing.T,
) guestGatewayHTTPProbe {
	t.Helper()

	return func(
		context.Context,
		networkprobe.GatewayHTTPSettings,
	) error {
		t.Fatal("unexpected gateway HTTP execution")

		return nil
	}
}

func guestGatewayNativeReadinessRejectWait(
	t *testing.T,
) func(context.Context, time.Duration) error {
	t.Helper()

	return func(context.Context, time.Duration) error {
		t.Fatal("unexpected gateway readiness retry")

		return nil
	}
}

func TestGuestGatewayNativeReadinessBinding(t *testing.T) {
	network := guestGatewayNativeReadinessTestNetwork()

	var operations []string

	service := &guestServiceLifecycle{
		owned: true,
		execute: func(
			ctx context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			operations = append(operations, "service")

			if operation != guestServiceShow {
				t.Fatal("readiness attempted a service mutation")
			}

			if _, ok := ctx.Deadline(); !ok {
				t.Fatal("native state observation is not bounded")
			}

			return guestServiceLifecycleActiveState(), nil
		},
	}

	err := waitForNativeGuestGatewayWith(
		t.Context(),
		service,
		network,
		func(
			ctx context.Context,
			settings networkprobe.GatewayHTTPSettings,
		) error {
			operations = append(operations, "http")

			expected := networkprobe.GatewayHTTPSettings{
				Source:  network.Address.Addr(),
				Gateway: network.Gateway.Address,
			}

			if settings != expected {
				t.Fatalf("unexpected gateway HTTP settings: %+v", settings)
			}

			deadline, ok := ctx.Deadline()
			if !ok {
				t.Fatal("native HTTP observation is not bounded")
			}

			remaining := time.Until(deadline)

			if remaining <= 0 ||
				remaining > guestGatewayReadinessHTTPTimeout {
				t.Fatalf("unexpected native HTTP deadline: %v", remaining)
			}

			return nil
		},
		guestGatewayNativeReadinessRejectWait(t),
	)

	if err != nil || !service.owned || service.closed {
		t.Fatalf("native readiness: owned=%v err=%v", service.owned, err)
	}

	assertGuestGatewayReadinessSequence(
		t, operations, "service", "http",
	)
}

func TestGuestGatewayNativeReadinessRetryBinding(t *testing.T) {
	failure := errors.New("injected native HTTP failure")
	network := guestGatewayNativeReadinessTestNetwork()

	var operations []string
	probes := 0

	service := &guestServiceLifecycle{
		owned: true,
		execute: func(
			_ context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			operations = append(operations, "service")

			if operation != guestServiceShow {
				t.Fatal("readiness attempted a service mutation")
			}

			return guestServiceLifecycleActiveState(), nil
		},
	}

	err := waitForNativeGuestGatewayWith(
		t.Context(),
		service,
		network,
		func(
			_ context.Context,
			settings networkprobe.GatewayHTTPSettings,
		) error {
			operations = append(operations, "http")

			probes++

			if settings.Source != network.Address.Addr() ||
				settings.Gateway != network.Gateway.Address {
				t.Fatal("retry changed gateway endpoint binding")
			}

			if probes == 1 {
				return failure
			}

			return nil
		},
		func(
			_ context.Context,
			delay time.Duration,
		) error {
			operations = append(operations, "wait")

			if delay != guestGatewayReadinessInterval {
				t.Fatalf("unexpected native retry delay: %v", delay)
			}

			return nil
		},
	)

	if err != nil || !service.owned || probes != 2 {
		t.Fatalf(
			"native retry: owned=%v probes=%d err=%v",
			service.owned, probes, err,
		)
	}

	assertGuestGatewayReadinessSequence(
		t,
		operations,
		"service",
		"http",
		"wait",
		"service",
		"http",
	)
}

func TestGuestGatewayNativeReadinessServiceFailure(t *testing.T) {
	failure := errors.New("injected native service observation failure")

	service := &guestServiceLifecycle{
		owned: true,
		execute: func(
			context.Context,
			guestServiceOperation,
		) (guestServiceState, error) {
			return guestServiceState{}, failure
		},
	}

	err := waitForNativeGuestGatewayWith(
		t.Context(),
		service,
		guestGatewayNativeReadinessTestNetwork(),
		guestGatewayNativeReadinessRejectHTTP(t),
		guestGatewayNativeReadinessRejectWait(t),
	)

	if !service.owned ||
		!errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, errGuestServiceLifecycle) ||
		!errors.Is(err, failure) {
		t.Fatalf("native service failure: owned=%v err=%v", service.owned, err)
	}
}

func TestGuestGatewayNativeReadinessCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	service := guestGatewayNativeReadinessRejectExecution(t)

	err := waitForNativeGuestGatewayWith(
		ctx,
		service,
		guestGatewayNativeReadinessTestNetwork(),
		guestGatewayNativeReadinessRejectHTTP(t),
		guestGatewayNativeReadinessRejectWait(t),
	)

	if !service.owned ||
		!errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled native readiness: %v", err)
	}
}

func TestGuestGatewayNativeReadinessInvalidNetwork(t *testing.T) {
	valid := guestGatewayNativeReadinessTestNetwork()

	missingPrefix := valid
	missingPrefix.Address = netip.Prefix{}

	outsidePrefix := valid
	outsidePrefix.Gateway.Address = netip.MustParseAddr("192.168.128.1")

	identical := valid
	identical.Gateway.Address = identical.Address.Addr()

	ipv6 := valid
	ipv6.Address = netip.MustParsePrefix("2001:db8::2/64")
	ipv6.Gateway.Address = netip.MustParseAddr("2001:db8::1")

	for _, network := range []profile.GuestNetworkProfile{
		{},
		missingPrefix,
		outsidePrefix,
		identical,
		ipv6,
	} {
		service := guestGatewayNativeReadinessRejectExecution(t)

		err := waitForNativeGuestGatewayWith(
			t.Context(),
			service,
			network,
			guestGatewayNativeReadinessRejectHTTP(t),
			guestGatewayNativeReadinessRejectWait(t),
		)

		if !service.owned ||
			!errors.Is(err, errGuestGatewayReadiness) {
			t.Fatalf("invalid native network: %v", err)
		}
	}
}

func TestGuestGatewayNativeReadinessInvalidOwnership(t *testing.T) {
	unowned := guestGatewayNativeReadinessRejectExecution(t)
	unowned.owned = false

	closed := guestGatewayNativeReadinessRejectExecution(t)
	closed.closed = true
	closed.owned = false

	for _, service := range []*guestServiceLifecycle{
		nil,
		{},
		unowned,
		closed,
	} {
		err := waitForNativeGuestGatewayWith(
			t.Context(),
			service,
			guestGatewayNativeReadinessTestNetwork(),
			guestGatewayNativeReadinessRejectHTTP(t),
			guestGatewayNativeReadinessRejectWait(t),
		)

		if !errors.Is(err, errGuestGatewayReadiness) {
			t.Fatalf("invalid service ownership: %v", err)
		}
	}
}

func TestGuestGatewayNativeReadinessInvalidDependencies(t *testing.T) {
	var missing context.Context

	service := guestGatewayNativeReadinessRejectExecution(t)
	probe := guestGatewayNativeReadinessRejectHTTP(t)
	wait := guestGatewayNativeReadinessRejectWait(t)

	tests := []struct {
		ctx   context.Context
		probe guestGatewayHTTPProbe
		wait  func(context.Context, time.Duration) error
	}{
		{
			ctx:   missing,
			probe: probe,
			wait:  wait,
		},
		{
			ctx:  t.Context(),
			wait: wait,
		},
		{
			ctx:   t.Context(),
			probe: probe,
		},
	}

	for _, test := range tests {
		err := waitForNativeGuestGatewayWith(
			test.ctx,
			service,
			guestGatewayNativeReadinessTestNetwork(),
			test.probe,
			test.wait,
		)

		if !errors.Is(err, errGuestGatewayReadiness) {
			t.Fatalf("invalid native readiness dependencies: %v", err)
		}
	}
}

func TestGuestGatewayNativeReadinessNativeCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := waitForNativeGuestGateway(
		ctx,
		guestGatewayNativeReadinessRejectExecution(t),
		guestGatewayNativeReadinessTestNetwork(),
	)

	if !errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled native wrapper: %v", err)
	}
}

func TestGuestGatewayNativeReadinessNativeUnowned(t *testing.T) {
	service := guestGatewayNativeReadinessRejectExecution(t)
	service.owned = false

	err := waitForNativeGuestGateway(
		t.Context(),
		service,
		guestGatewayNativeReadinessTestNetwork(),
	)

	if !errors.Is(err, errGuestGatewayReadiness) {
		t.Fatalf("unowned native wrapper: %v", err)
	}
}

func TestGuestGatewayNativeReadinessWaitElapsed(t *testing.T) {
	delay := 10 * time.Millisecond
	started := time.Now()

	err := waitGuestGatewayRetry(t.Context(), delay)

	if err != nil || time.Since(started) < delay {
		t.Fatalf("native retry wait: elapsed=%v err=%v", time.Since(started), err)
	}
}

func TestGuestGatewayNativeReadinessWaitCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := waitGuestGatewayRetry(ctx, time.Second)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled native retry wait: %v", err)
	}
}

func TestGuestGatewayNativeReadinessWaitDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		20*time.Millisecond,
	)
	defer cancel()

	err := waitGuestGatewayRetry(ctx, time.Second)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired native retry wait: %v", err)
	}
}

func TestGuestGatewayNativeReadinessWaitInvalid(t *testing.T) {
	var missing context.Context

	if err := waitGuestGatewayRetry(
		missing,
		time.Second,
	); !errors.Is(err, errGuestGatewayReadiness) {
		t.Fatalf("missing retry context: %v", err)
	}

	for _, delay := range []time.Duration{
		0,
		-time.Second,
		guestGatewayReadinessInterval + time.Second,
	} {
		err := waitGuestGatewayRetry(t.Context(), delay)

		if !errors.Is(err, errGuestGatewayReadiness) {
			t.Fatalf("invalid retry interval %v: %v", delay, err)
		}
	}
}
