package networkprobe

import (
	"context"
	"errors"
	"net/netip"
	"testing"
)

func gatewayHTTPTestSettings() GatewayHTTPSettings {
	return GatewayHTTPSettings{
		Source:  netip.MustParseAddr("192.168.127.2"),
		Gateway: netip.MustParseAddr("192.168.127.1"),
	}
}

func TestGatewayHTTPSettingsValid(t *testing.T) {
	if !gatewayHTTPTestSettings().Valid() {
		t.Fatal("valid gateway HTTP settings rejected")
	}
}

func TestGatewayHTTPSettingsInvalid(t *testing.T) {
	valid := gatewayHTTPTestSettings()

	addresses := []netip.Addr{
		{},
		netip.MustParseAddr("0.0.0.0"),
		netip.MustParseAddr("224.0.0.1"),
		netip.MustParseAddr("::1"),
		netip.MustParseAddr("::ffff:192.168.127.1"),
	}

	for _, address := range addresses {
		invalidSource := valid
		invalidSource.Source = address

		invalidGateway := valid
		invalidGateway.Gateway = address

		if invalidSource.Valid() || invalidGateway.Valid() {
			t.Fatalf("invalid gateway HTTP endpoint accepted: %v", address)
		}
	}

	identical := valid
	identical.Gateway = identical.Source

	if identical.Valid() {
		t.Fatal("identical source and gateway accepted")
	}
}

func TestGatewayHTTPBinding(t *testing.T) {
	ctx := t.Context()
	settings := gatewayHTTPTestSettings()
	probes := 0

	err := probeGatewayHTTPWith(
		ctx,
		settings,
		func(
			execution context.Context,
			source netip.Addr,
			target netip.AddrPort,
		) error {
			probes++

			if execution != ctx ||
				source != settings.Source ||
				target != netip.AddrPortFrom(settings.Gateway, 8080) {
				t.Fatalf("unexpected HTTP binding: %v -> %v", source, target)
			}

			return nil
		},
	)

	if err != nil || probes != 1 {
		t.Fatalf("gateway HTTP probe: probes=%d err=%v", probes, err)
	}
}

func TestGatewayHTTPFailure(t *testing.T) {
	failure := errors.New("injected gateway HTTP failure")
	probes := 0

	err := probeGatewayHTTPWith(
		t.Context(),
		gatewayHTTPTestSettings(),
		func(
			context.Context,
			netip.Addr,
			netip.AddrPort,
		) error {
			probes++

			return failure
		},
	)

	if probes != 1 ||
		!errors.Is(err, errGatewayHTTPUnavailable) ||
		!errors.Is(err, failure) {
		t.Fatalf("gateway HTTP failure: probes=%d err=%v", probes, err)
	}
}

func TestGatewayHTTPCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	failure := errors.New("injected HTTP exchange failure")

	err := probeGatewayHTTPWith(
		ctx,
		gatewayHTTPTestSettings(),
		func(
			context.Context,
			netip.Addr,
			netip.AddrPort,
		) error {
			cancel()

			return failure
		},
	)

	if !errors.Is(err, errGatewayHTTPUnavailable) ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, failure) {
		t.Fatalf("cancelled gateway exchange: %v", err)
	}
}

func TestGatewayHTTPCancelledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := probeGatewayHTTPWith(
		ctx,
		gatewayHTTPTestSettings(),
		func(
			context.Context,
			netip.Addr,
			netip.AddrPort,
		) error {
			t.Fatal("cancelled gateway HTTP probe acquired a socket")

			return nil
		},
	)

	if !errors.Is(err, errGatewayHTTPUnavailable) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled HTTP acquisition: %v", err)
	}
}

func TestGatewayHTTPInvalidDependencies(t *testing.T) {
	var missing context.Context

	probe := func(
		context.Context,
		netip.Addr,
		netip.AddrPort,
	) error {
		t.Fatal("invalid HTTP dependencies reached probe execution")

		return nil
	}

	tests := []struct {
		ctx      context.Context
		settings GatewayHTTPSettings
		probe    func(context.Context, netip.Addr, netip.AddrPort) error
	}{
		{
			ctx:      missing,
			settings: gatewayHTTPTestSettings(),
			probe:    probe,
		},
		{
			ctx:      t.Context(),
			settings: gatewayHTTPTestSettings(),
		},
		{
			ctx:   t.Context(),
			probe: probe,
		},
	}

	for _, test := range tests {
		err := probeGatewayHTTPWith(
			test.ctx,
			test.settings,
			test.probe,
		)

		if !errors.Is(err, errGatewayHTTPUnavailable) {
			t.Fatalf("invalid HTTP dependencies: %v", err)
		}
	}
}

func TestGatewayHTTPNativeCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := ProbeGatewayHTTP(ctx, gatewayHTTPTestSettings())

	if !errors.Is(err, errGatewayHTTPUnavailable) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled native HTTP probe: %v", err)
	}
}

func TestGatewayHTTPNativeInvalid(t *testing.T) {
	err := ProbeGatewayHTTP(
		t.Context(),
		GatewayHTTPSettings{},
	)

	if !errors.Is(err, errGatewayHTTPUnavailable) {
		t.Fatalf("invalid native HTTP settings: %v", err)
	}
}
