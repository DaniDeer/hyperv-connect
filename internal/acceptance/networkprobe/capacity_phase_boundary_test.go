package networkprobe

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"
)

func TestCapacityProbePhaseExpiredDeadline(t *testing.T) {
	f := newCapacityPhaseTestFixture(t)

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	err := f.run(ctx)

	if !errors.Is(err, context.DeadlineExceeded) ||
		len(f.calls) != 0 {
		t.Fatalf(
			"expired capacity phase: calls=%v err=%v",
			f.calls, err,
		)
	}
}

func TestCapacityProbePhaseNativeInvalidConfiguration(t *testing.T) {
	f := newCapacityPhaseTestFixture(t)

	cases := []struct {
		external ExternalProbeSettings
		local    LocalConnectivitySettings
	}{
		{
			external: ExternalProbeSettings{},
			local:    f.local,
		},
		{
			external: f.external,
			local:    LocalConnectivitySettings{},
		},
	}

	for _, tc := range cases {
		err := RunCapacity(
			t.Context(),
			tc.external,
			tc.local,
		)

		if !errors.Is(err, errCapacityProbePhaseUnavailable) {
			t.Fatalf("invalid native capacity configuration: %v", err)
		}
	}
}

func TestCapacityProbePhaseNativeMismatchedSource(t *testing.T) {
	f := newCapacityPhaseTestFixture(t)

	f.local.Source = netip.MustParseAddr("192.0.2.3")

	err := RunCapacity(
		t.Context(),
		f.external,
		f.local,
	)

	if !errors.Is(err, errCapacityProbePhaseUnavailable) {
		t.Fatalf("mismatched native capacity sources: %v", err)
	}
}

func TestCapacityProbePhaseNativeCancelled(t *testing.T) {
	f := newCapacityPhaseTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := RunCapacity(
		ctx,
		f.external,
		f.local,
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled native capacity phase: %v", err)
	}
}

func TestCapacityProbePhaseNativeBindings(t *testing.T) {
	ops := newNativeCapacityProbePhaseOperations()

	if !ops.valid() {
		t.Fatal("incomplete native capacity binding")
	}

	f := newCapacityPhaseTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	httpTarget := netip.AddrPortFrom(
		f.local.Gateway,
		localConnectivityHTTPPort,
	)

	dnsTarget := netip.AddrPortFrom(
		f.local.Gateway,
		localConnectivityDNSPort,
	)

	tests := []struct {
		name string
		run  func() error
	}{
		{
			name: "external forwarding capacity",
			run: func() error {
				return ops.external(
					ctx,
					f.external.Source,
					f.external.TCPAllowed,
					f.external.UDPAllowed,
					f.external.DNSRCode,
				)
			},
		},
		{
			name: "local HTTP capacity",
			run: func() error {
				return ops.httpCapacity(
					ctx,
					f.local.Source,
					httpTarget,
				)
			},
		},
		{
			name: "local DNS TCP capacity",
			run: func() error {
				return ops.tcpDNSCapacity(
					ctx,
					f.local.Source,
					dnsTarget,
					f.local.DNSName,
					f.local.DNSAddress,
				)
			},
		},
		{
			name: "local UDP DNS",
			run: func() error {
				return ops.udpDNS(
					ctx,
					f.local.Source,
					dnsTarget,
					f.local.DNSName,
					f.local.DNSAddress,
				)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.run(); !errors.Is(
				err, context.Canceled,
			) {
				t.Fatalf("cancelled native capacity binding: %v", err)
			}
		})
	}
}
