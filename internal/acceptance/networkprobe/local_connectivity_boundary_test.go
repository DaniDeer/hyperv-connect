package networkprobe

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"
)

func TestLocalConnectivityExpiredDeadline(t *testing.T) {
	f := newLocalConnectivityTestFixture(t)

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	err := f.run(ctx)

	if !errors.Is(err, context.DeadlineExceeded) ||
		len(f.calls) != 0 {
		t.Fatalf(
			"expired connectivity: calls=%v err=%v",
			f.calls, err,
		)
	}
}

func TestLocalConnectivityNativeInvalidConfiguration(t *testing.T) {
	err := RunLocalConnectivity(
		t.Context(),
		LocalConnectivitySettings{},
	)

	if !errors.Is(err, errLocalConnectivityUnavailable) {
		t.Fatalf("invalid native configuration: %v", err)
	}
}

func TestLocalConnectivityNativeCancelled(t *testing.T) {
	f := newLocalConnectivityTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := RunLocalConnectivity(
		ctx,
		f.settings,
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled native connectivity: %v", err)
	}
}

func TestLocalConnectivityNativeBindings(t *testing.T) {
	ops := newNativeLocalConnectivityOperations()

	if !ops.valid() {
		t.Fatal("incomplete native connectivity binding")
	}

	f := newLocalConnectivityTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	httpTarget := netip.AddrPortFrom(
		f.settings.Gateway,
		localConnectivityHTTPPort,
	)

	dnsTarget := netip.AddrPortFrom(
		f.settings.Gateway,
		localConnectivityDNSPort,
	)

	tests := []struct {
		name string
		run  func() error
	}{
		{
			name: "HTTP",
			run: func() error {
				return ops.http(
					ctx,
					f.settings.Source,
					httpTarget,
				)
			},
		},
		{
			name: "UDP DNS",
			run: func() error {
				return ops.udpDNS(
					ctx,
					f.settings.Source,
					dnsTarget,
					f.settings.GatewayName,
					f.settings.Gateway,
				)
			},
		},
		{
			name: "TCP DNS",
			run: func() error {
				return ops.tcpDNS(
					ctx,
					f.settings.Source,
					dnsTarget,
					f.settings.GatewayName,
					f.settings.Gateway,
				)
			},
		},
		{
			name: "system resolver",
			run: func() error {
				return ops.resolver(
					ctx,
					f.settings.GatewayName,
					f.settings.Gateway,
				)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.run(); !errors.Is(
				err, context.Canceled,
			) {
				t.Fatalf("cancelled native binding: %v", err)
			}
		})
	}
}

func TestLocalConnectivityInvalidSourceBoundary(t *testing.T) {
	f := newLocalConnectivityTestFixture(t)

	f.settings.Source = netip.MustParseAddr("224.0.0.1")

	err := f.run(t.Context())

	if !errors.Is(err, errLocalConnectivityUnavailable) ||
		len(f.calls) != 0 {
		t.Fatalf(
			"invalid source: calls=%v err=%v",
			f.calls, err,
		)
	}
}
