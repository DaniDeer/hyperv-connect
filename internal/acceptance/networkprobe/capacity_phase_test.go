package networkprobe

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
)

var errCapacityPhaseTestFailure = errors.New(
	"capacity phase test operation failed",
)

type capacityPhaseTestFixture struct {
	t        *testing.T
	external ExternalProbeSettings
	local    LocalConnectivitySettings

	calls    []string
	failAt   string
	cancelAt string
	cancel   context.CancelFunc
}

func newCapacityPhaseTestFixture(
	t *testing.T,
) *capacityPhaseTestFixture {
	t.Helper()

	return &capacityPhaseTestFixture{
		t: t,
		external: newExternalPhaseTestFixture(
			t,
			externalProbeInitial,
			true,
		).settings,
		local: newLocalConnectivityTestFixture(t).settings,
	}
}

func capacityPhaseTestStages() []string {
	return []string{
		"external_capacity",
		"http_capacity",
		"tcp_dns_capacity",
		"udp_dns",
	}
}

func (f *capacityPhaseTestFixture) step(
	name string,
) error {
	f.calls = append(f.calls, name)

	if f.cancelAt == name && f.cancel != nil {
		f.cancel()
	}

	if f.failAt == name {
		return errCapacityPhaseTestFailure
	}

	return nil
}

func (f *capacityPhaseTestFixture) externalCapacity(
	_ context.Context,
	source netip.Addr,
	tcpTargets [2]netip.AddrPort,
	udpTarget netip.AddrPort,
	rcode uint8,
) error {
	f.t.Helper()

	if source != f.external.Source ||
		tcpTargets != f.external.TCPAllowed ||
		udpTarget != f.external.UDPAllowed ||
		rcode != f.external.DNSRCode {
		f.t.Fatal("incorrect external capacity binding")
	}

	return f.step("external_capacity")
}

func (f *capacityPhaseTestFixture) httpCapacity(
	_ context.Context,
	source netip.Addr,
	target netip.AddrPort,
) error {
	f.t.Helper()

	if source != f.local.Source ||
		target != netip.AddrPortFrom(
			f.local.Gateway,
			8080,
		) {
		f.t.Fatal("incorrect HTTP capacity binding")
	}

	return f.step("http_capacity")
}

func (f *capacityPhaseTestFixture) dnsBinding(
	source netip.Addr,
	target netip.AddrPort,
	name string,
	address netip.Addr,
) {
	f.t.Helper()

	if source != f.local.Source ||
		target != netip.AddrPortFrom(
			f.local.Gateway,
			53,
		) ||
		name != f.local.DNSName ||
		address != f.local.DNSAddress {
		f.t.Fatal("incorrect local capacity DNS binding")
	}
}

func (f *capacityPhaseTestFixture) tcpDNSCapacity(
	_ context.Context,
	source netip.Addr,
	target netip.AddrPort,
	name string,
	address netip.Addr,
) error {
	f.dnsBinding(
		source,
		target,
		name,
		address,
	)

	return f.step("tcp_dns_capacity")
}

func (f *capacityPhaseTestFixture) udpDNS(
	_ context.Context,
	source netip.Addr,
	target netip.AddrPort,
	name string,
	address netip.Addr,
) error {
	f.dnsBinding(
		source,
		target,
		name,
		address,
	)

	return f.step("udp_dns")
}

func (f *capacityPhaseTestFixture) operations() capacityProbePhaseOperations {
	return capacityProbePhaseOperations{
		external:       f.externalCapacity,
		httpCapacity:   f.httpCapacity,
		tcpDNSCapacity: f.tcpDNSCapacity,
		udpDNS:         f.udpDNS,
	}
}

func (f *capacityPhaseTestFixture) run(
	ctx context.Context,
) error {
	return runCapacityProbePhaseWith(
		ctx,
		f.external,
		f.local,
		f.operations(),
	)
}

func TestCapacityProbePhaseValidSequence(t *testing.T) {
	f := newCapacityPhaseTestFixture(t)

	err := f.run(t.Context())

	if err != nil ||
		!slices.Equal(
			f.calls,
			capacityPhaseTestStages(),
		) {
		t.Fatalf(
			"capacity phase: calls=%v err=%v",
			f.calls, err,
		)
	}
}

func TestCapacityProbePhaseStageFailures(t *testing.T) {
	stages := capacityPhaseTestStages()

	for index, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			f := newCapacityPhaseTestFixture(t)

			f.failAt = stage

			err := f.run(t.Context())

			if !errors.Is(err, errCapacityPhaseTestFailure) ||
				!slices.Equal(f.calls, stages[:index+1]) {
				t.Fatalf(
					"failure at %s: calls=%v err=%v",
					stage, f.calls, err,
				)
			}
		})
	}
}

func TestCapacityProbePhaseStageCancellation(t *testing.T) {
	stages := capacityPhaseTestStages()

	for index, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			f := newCapacityPhaseTestFixture(t)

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

func TestCapacityProbePhaseCombinedFailure(t *testing.T) {
	f := newCapacityPhaseTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.failAt = "tcp_dns_capacity"
	f.cancelAt = "tcp_dns_capacity"
	f.cancel = cancel

	err := f.run(ctx)

	if !errors.Is(err, errCapacityPhaseTestFailure) ||
		!errors.Is(err, context.Canceled) ||
		!slices.Equal(
			f.calls,
			capacityPhaseTestStages()[:3],
		) {
		t.Fatalf(
			"combined failure: calls=%v err=%v",
			f.calls, err,
		)
	}
}

func TestCapacityProbePhaseCancelledBeforeStart(t *testing.T) {
	f := newCapacityPhaseTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := f.run(ctx)

	if !errors.Is(err, context.Canceled) ||
		len(f.calls) != 0 {
		t.Fatalf(
			"cancelled capacity phase: calls=%v err=%v",
			f.calls, err,
		)
	}
}

func TestCapacityProbePhaseZeroDNSCode(t *testing.T) {
	f := newCapacityPhaseTestFixture(t)

	f.external.DNSRCode = 0

	err := f.run(t.Context())

	if err != nil ||
		!slices.Equal(
			f.calls,
			capacityPhaseTestStages(),
		) {
		t.Fatalf(
			"valid zero DNS code: calls=%v err=%v",
			f.calls, err,
		)
	}
}

func TestCapacityProbePhaseInvalidExternalSettings(t *testing.T) {
	f := newCapacityPhaseTestFixture(t)

	f.external.TCPAllowed[1] = f.external.TCPAllowed[0]

	err := f.run(t.Context())

	if err == nil || len(f.calls) != 0 {
		t.Fatal("invalid external capacity settings accepted")
	}
}

func TestCapacityProbePhaseInvalidLocalSettings(t *testing.T) {
	f := newCapacityPhaseTestFixture(t)

	f.local.DNSAddress = netip.Addr{}

	err := f.run(t.Context())

	if err == nil || len(f.calls) != 0 {
		t.Fatal("invalid local capacity settings accepted")
	}
}

func TestCapacityProbePhaseMismatchedSource(t *testing.T) {
	f := newCapacityPhaseTestFixture(t)

	f.local.Source = netip.MustParseAddr("192.0.2.3")

	err := f.run(t.Context())

	if err == nil || len(f.calls) != 0 {
		t.Fatal("mismatched capacity sources accepted")
	}
}

func TestCapacityProbePhaseInvalidDependencies(t *testing.T) {
	f := newCapacityPhaseTestFixture(t)

	variants := []capacityProbePhaseOperations{
		{},
		f.operations(),
		f.operations(),
		f.operations(),
		f.operations(),
	}

	variants[1].external = nil
	variants[2].httpCapacity = nil
	variants[3].tcpDNSCapacity = nil
	variants[4].udpDNS = nil

	for _, ops := range variants {
		err := runCapacityProbePhaseWith(
			t.Context(),
			f.external,
			f.local,
			ops,
		)

		if err == nil || len(f.calls) != 0 {
			t.Fatal("invalid capacity dependencies accepted")
		}
	}
}
