package networkprobe

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
)

var errLocalConnectivityTestFailure = errors.New(
	"local connectivity test operation failed",
)

type localConnectivityTestFixture struct {
	t        *testing.T
	settings LocalConnectivitySettings

	calls    []string
	failAt   string
	cancelAt string
	cancel   context.CancelFunc
}

func newLocalConnectivityTestFixture(
	t *testing.T,
) *localConnectivityTestFixture {
	t.Helper()

	return &localConnectivityTestFixture{
		t: t,
		settings: LocalConnectivitySettings{
			Source:      netip.MustParseAddr("192.0.2.2"),
			Gateway:     netip.MustParseAddr("192.0.2.1"),
			GatewayName: "gateway.hyperv-connect.test",
			DNSName:     "example.test",
			DNSAddress:  netip.MustParseAddr("192.0.2.42"),
		},
	}
}

func localConnectivityTestStages() []string {
	return []string{
		"http",
		"gateway_udp_dns",
		"gateway_tcp_dns",
		"gateway_resolver",
		"host_udp_dns",
		"host_tcp_dns",
		"host_resolver",
	}
}

func (f *localConnectivityTestFixture) step(
	name string,
) error {
	f.calls = append(f.calls, name)

	if f.cancelAt == name && f.cancel != nil {
		f.cancel()
	}

	if f.failAt == name {
		return errLocalConnectivityTestFailure
	}

	return nil
}

func (f *localConnectivityTestFixture) http(
	_ context.Context,
	source netip.Addr,
	target netip.AddrPort,
) error {
	f.t.Helper()

	if source != f.settings.Source ||
		target != netip.AddrPortFrom(
			f.settings.Gateway,
			8080,
		) {
		f.t.Fatalf("unexpected HTTP binding: %v %v",
			source, target)
	}

	return f.step("http")
}

func (f *localConnectivityTestFixture) dnsIdentity(
	name string,
	address netip.Addr,
) string {
	f.t.Helper()

	switch name {
	case f.settings.GatewayName:
		if address != f.settings.Gateway {
			f.t.Fatal("incorrect gateway DNS expectation")
		}

		return "gateway"

	case f.settings.DNSName:
		if address != f.settings.DNSAddress {
			f.t.Fatal("incorrect host DNS expectation")
		}

		return "host"

	default:
		f.t.Fatalf("unexpected DNS name: %q", name)

		return ""
	}
}

func (f *localConnectivityTestFixture) dnsEndpoint(
	source netip.Addr,
	target netip.AddrPort,
) {
	f.t.Helper()

	if source != f.settings.Source ||
		target != netip.AddrPortFrom(
			f.settings.Gateway,
			53,
		) {
		f.t.Fatalf("unexpected DNS endpoint: %v %v",
			source, target)
	}
}

func (f *localConnectivityTestFixture) udpDNS(
	_ context.Context,
	source netip.Addr,
	target netip.AddrPort,
	name string,
	address netip.Addr,
) error {
	f.dnsEndpoint(source, target)

	return f.step(
		f.dnsIdentity(name, address) + "_udp_dns",
	)
}

func (f *localConnectivityTestFixture) tcpDNS(
	_ context.Context,
	source netip.Addr,
	target netip.AddrPort,
	name string,
	address netip.Addr,
) error {
	f.dnsEndpoint(source, target)

	return f.step(
		f.dnsIdentity(name, address) + "_tcp_dns",
	)
}

func (f *localConnectivityTestFixture) resolver(
	_ context.Context,
	name string,
	address netip.Addr,
) error {
	return f.step(
		f.dnsIdentity(name, address) + "_resolver",
	)
}

func (f *localConnectivityTestFixture) operations() localConnectivityOperations {
	return localConnectivityOperations{
		http:     f.http,
		udpDNS:   f.udpDNS,
		tcpDNS:   f.tcpDNS,
		resolver: f.resolver,
	}
}

func (f *localConnectivityTestFixture) run(
	ctx context.Context,
) error {
	return runLocalConnectivityWith(
		ctx,
		f.settings,
		f.operations(),
	)
}

func TestLocalConnectivityPortContract(t *testing.T) {
	if localConnectivityHTTPPort != 8080 ||
		localConnectivityDNSPort != 53 {
		t.Fatal("unexpected gateway service ports")
	}
}

func TestLocalConnectivityValidSequence(t *testing.T) {
	f := newLocalConnectivityTestFixture(t)

	err := f.run(t.Context())

	if err != nil ||
		!slices.Equal(
			f.calls,
			localConnectivityTestStages(),
		) {
		t.Fatalf("local connectivity: calls=%v err=%v",
			f.calls, err)
	}
}

func TestLocalConnectivityCanonicalDNSNames(t *testing.T) {
	f := newLocalConnectivityTestFixture(t)

	f.settings.GatewayName = "Gateway.HyperV-Connect.Test."
	f.settings.DNSName = "Example.Test."

	err := f.run(t.Context())

	if err != nil ||
		!slices.Equal(
			f.calls,
			localConnectivityTestStages(),
		) {
		t.Fatalf("canonical DNS names: calls=%v err=%v",
			f.calls, err)
	}
}

func TestLocalConnectivityStageFailures(t *testing.T) {
	stages := localConnectivityTestStages()

	for index, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			f := newLocalConnectivityTestFixture(t)

			f.failAt = stage

			err := f.run(t.Context())

			if !errors.Is(err, errLocalConnectivityTestFailure) ||
				!slices.Equal(f.calls, stages[:index+1]) {
				t.Fatalf(
					"failure at %s: calls=%v err=%v",
					stage, f.calls, err,
				)
			}
		})
	}
}

func TestLocalConnectivityStageCancellation(t *testing.T) {
	stages := localConnectivityTestStages()

	for index, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			f := newLocalConnectivityTestFixture(t)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			f.cancelAt = stage
			f.cancel = cancel

			err := f.run(ctx)

			if !errors.Is(err, context.Canceled) ||
				!slices.Equal(f.calls, stages[:index+1]) {
				t.Fatalf(
					"cancellation at %s: calls=%v err=%v",
					stage, f.calls, err,
				)
			}
		})
	}
}

func TestLocalConnectivityCombinedFailure(t *testing.T) {
	f := newLocalConnectivityTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.failAt = "gateway_tcp_dns"
	f.cancelAt = "gateway_tcp_dns"
	f.cancel = cancel

	err := f.run(ctx)

	if !errors.Is(err, errLocalConnectivityTestFailure) ||
		!errors.Is(err, context.Canceled) ||
		!slices.Equal(
			f.calls,
			localConnectivityTestStages()[:3],
		) {
		t.Fatalf("combined failure: calls=%v err=%v",
			f.calls, err)
	}
}

func TestLocalConnectivityCancelledBeforeStart(t *testing.T) {
	f := newLocalConnectivityTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := f.run(ctx)

	if !errors.Is(err, context.Canceled) ||
		len(f.calls) != 0 {
		t.Fatalf("cancelled connectivity: calls=%v err=%v",
			f.calls, err)
	}
}

func TestLocalConnectivityInvalidSettings(t *testing.T) {
	changes := []func(*LocalConnectivitySettings){
		func(s *LocalConnectivitySettings) {
			s.Source = netip.Addr{}
		},
		func(s *LocalConnectivitySettings) {
			s.Source = netip.MustParseAddr("::1")
		},
		func(s *LocalConnectivitySettings) {
			s.Source = netip.MustParseAddr("0.0.0.0")
		},
		func(s *LocalConnectivitySettings) {
			s.Gateway = netip.Addr{}
		},
		func(s *LocalConnectivitySettings) {
			s.Gateway = netip.MustParseAddr("224.0.0.1")
		},
		func(s *LocalConnectivitySettings) {
			s.Gateway = s.Source
		},
		func(s *LocalConnectivitySettings) {
			s.GatewayName = ""
		},
		func(s *LocalConnectivitySettings) {
			s.GatewayName = "invalid..name"
		},
		func(s *LocalConnectivitySettings) {
			s.DNSName = ""
		},
		func(s *LocalConnectivitySettings) {
			s.DNSName = "https://example.test"
		},
		func(s *LocalConnectivitySettings) {
			s.DNSAddress = netip.Addr{}
		},
		func(s *LocalConnectivitySettings) {
			s.DNSAddress = netip.MustParseAddr("::1")
		},
		func(s *LocalConnectivitySettings) {
			s.DNSAddress = netip.MustParseAddr("0.0.0.0")
		},
		func(s *LocalConnectivitySettings) {
			s.DNSAddress = netip.MustParseAddr("224.0.0.1")
		},
	}

	for index, change := range changes {
		f := newLocalConnectivityTestFixture(t)

		change(&f.settings)

		err := f.run(t.Context())

		if err == nil || len(f.calls) != 0 {
			t.Fatalf("invalid settings %d accepted", index)
		}
	}
}

func TestLocalConnectivityInvalidDependencies(t *testing.T) {
	f := newLocalConnectivityTestFixture(t)

	variants := []localConnectivityOperations{
		{},
		f.operations(),
		f.operations(),
		f.operations(),
		f.operations(),
	}

	variants[1].http = nil
	variants[2].udpDNS = nil
	variants[3].tcpDNS = nil
	variants[4].resolver = nil

	for _, ops := range variants {
		err := runLocalConnectivityWith(
			t.Context(),
			f.settings,
			ops,
		)

		if err == nil || len(f.calls) != 0 {
			t.Fatal("invalid connectivity dependencies accepted")
		}
	}
}
