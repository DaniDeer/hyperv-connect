package networkprobe

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var errExternalPhaseTestFailure = errors.New(
	"external probe phase test operation failed",
)

type externalPhaseTestFixture struct {
	t              *testing.T
	settings       ExternalProbeSettings
	phase          externalProbePhase
	waitForRelease bool

	calls    []string
	failAt   string
	cancelAt string
	cancel   context.CancelFunc

	counters receipt.Counters
}

func newExternalPhaseTestFixture(
	t *testing.T,
	phase externalProbePhase,
	waitForRelease bool,
) *externalPhaseTestFixture {
	t.Helper()

	f := &externalPhaseTestFixture{
		t:              t,
		phase:          phase,
		waitForRelease: waitForRelease,
		settings: ExternalProbeSettings{
			Source: netip.MustParseAddr("192.0.2.2"),
			TCPAllowed: [2]netip.AddrPort{
				netip.MustParseAddrPort("192.0.2.10:9001"),
				netip.MustParseAddrPort("192.0.2.10:9002"),
			},
			TCPDenied: netip.MustParseAddrPort(
				"192.0.2.10:9003",
			),
			UDPEcho: netip.MustParseAddrPort(
				"192.0.2.1:9000",
			),
			UDPAllowed: netip.MustParseAddrPort(
				"192.0.2.10:53",
			),
			UDPDenied: netip.MustParseAddrPort(
				"192.0.2.10:5353",
			),
			DNSRCode: 3,
		},
		counters: receipt.Counters{
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         33,
			ReceivedBytes:     49,
		},
	}

	if phase == externalProbeInitial {
		f.counters = receipt.Counters{
			SentDatagrams:     4,
			ReceivedDatagrams: 4,
			SentBytes:         132,
			ReceivedBytes:     196,
		}
	}

	return f
}

func (f *externalPhaseTestFixture) step(name string) error {
	f.calls = append(f.calls, name)

	if f.cancelAt == name && f.cancel != nil {
		f.cancel()
	}

	if f.failAt == name {
		return errExternalPhaseTestFailure
	}

	return nil
}

func (f *externalPhaseTestFixture) source(
	source netip.Addr,
) {
	f.t.Helper()

	if source != f.settings.Source {
		f.t.Fatalf("unexpected probe source: %v", source)
	}
}

func (f *externalPhaseTestFixture) echo(
	_ context.Context,
	source netip.Addr,
	target netip.AddrPort,
) error {
	f.source(source)

	if target != f.settings.UDPEcho {
		f.t.Fatalf("unexpected UDP echo target: %v", target)
	}

	return f.step("udp_echo")
}

func (f *externalPhaseTestFixture) tcp(
	_ context.Context,
	source netip.Addr,
	target netip.AddrPort,
	denied bool,
	waitForRelease bool,
) error {
	f.source(source)

	switch target {
	case f.settings.TCPAllowed[0]:
		if denied || waitForRelease {
			f.t.Fatal("incorrect first TCP admission contract")
		}

		return f.step("tcp_first")

	case f.settings.TCPAllowed[1]:
		if denied || waitForRelease != f.waitForRelease {
			f.t.Fatal("incorrect second TCP admission contract")
		}

		return f.step("tcp_second")

	case f.settings.TCPDenied:
		if !denied || waitForRelease {
			f.t.Fatal("incorrect TCP denial contract")
		}

		return f.step("tcp_denied")

	default:
		f.t.Fatalf("unexpected TCP target: %v", target)

		return errExternalPhaseTestFailure
	}
}

func (f *externalPhaseTestFixture) denyUDP(
	_ context.Context,
	source netip.Addr,
	target netip.AddrPort,
) error {
	f.source(source)

	if target != f.settings.UDPDenied {
		f.t.Fatalf("unexpected denied UDP target: %v", target)
	}

	return f.step("udp_denied")
}

func (f *externalPhaseTestFixture) udpFlow(
	_ context.Context,
	source netip.Addr,
	target netip.AddrPort,
	rcode uint8,
	observeIdle bool,
) (receipt.Counters, error) {
	f.source(source)

	if target != f.settings.UDPAllowed ||
		rcode != f.settings.DNSRCode ||
		observeIdle != (f.phase == externalProbeInitial) {
		f.t.Fatal("incorrect UDP flow observation contract")
	}

	if err := f.step("udp_flow"); err != nil {
		return receipt.Counters{}, err
	}

	return f.counters, nil
}

func (f *externalPhaseTestFixture) operations() externalProbePhaseOperations {
	return externalProbePhaseOperations{
		echo:    f.echo,
		tcp:     f.tcp,
		denyUDP: f.denyUDP,
		udpFlow: f.udpFlow,
	}
}

func (f *externalPhaseTestFixture) run(
	ctx context.Context,
) (receipt.Counters, error) {
	return runExternalProbePhaseWith(
		ctx,
		f.settings,
		f.phase,
		f.waitForRelease,
		f.operations(),
	)
}

func externalPhaseTestStages(
	phase externalProbePhase,
) []string {
	if phase == externalProbeInitial {
		return []string{
			"udp_echo",
			"tcp_first",
			"tcp_second",
			"tcp_denied",
			"udp_denied",
			"udp_flow",
		}
	}

	return []string{
		"tcp_first",
		"tcp_second",
		"udp_flow",
	}
}

func TestExternalProbePhaseInitialStandard(t *testing.T) {
	f := newExternalPhaseTestFixture(
		t, externalProbeInitial, false,
	)

	counters, err := f.run(t.Context())

	if err != nil ||
		counters != f.counters ||
		!slices.Equal(f.calls, externalPhaseTestStages(f.phase)) {
		t.Fatalf(
			"initial standard: calls=%v counters=%+v err=%v",
			f.calls, counters, err,
		)
	}
}

func TestExternalProbePhaseInitialCapacity(t *testing.T) {
	f := newExternalPhaseTestFixture(
		t, externalProbeInitial, true,
	)

	counters, err := f.run(t.Context())

	if err != nil ||
		counters != f.counters ||
		!slices.Equal(f.calls, externalPhaseTestStages(f.phase)) {
		t.Fatalf(
			"initial capacity: calls=%v counters=%+v err=%v",
			f.calls, counters, err,
		)
	}
}

func TestExternalProbePhaseRecoveredStandard(t *testing.T) {
	f := newExternalPhaseTestFixture(
		t, externalProbeRecovered, false,
	)

	counters, err := f.run(t.Context())

	if err != nil ||
		counters != f.counters ||
		!slices.Equal(f.calls, externalPhaseTestStages(f.phase)) {
		t.Fatalf(
			"recovered standard: calls=%v counters=%+v err=%v",
			f.calls, counters, err,
		)
	}
}

func TestExternalProbePhaseRecoveredCapacity(t *testing.T) {
	f := newExternalPhaseTestFixture(
		t, externalProbeRecovered, true,
	)

	counters, err := f.run(t.Context())

	if err != nil ||
		counters != f.counters ||
		!slices.Equal(f.calls, externalPhaseTestStages(f.phase)) {
		t.Fatalf(
			"recovered capacity: calls=%v counters=%+v err=%v",
			f.calls, counters, err,
		)
	}
}

func TestExternalProbePhaseStageFailures(t *testing.T) {
	for _, phase := range []externalProbePhase{
		externalProbeInitial,
		externalProbeRecovered,
	} {
		stages := externalPhaseTestStages(phase)

		for i, stage := range stages {
			f := newExternalPhaseTestFixture(t, phase, true)

			f.failAt = stage

			counters, err := f.run(t.Context())

			if !errors.Is(err, errExternalPhaseTestFailure) ||
				counters != (receipt.Counters{}) ||
				!slices.Equal(f.calls, stages[:i+1]) {
				t.Fatalf(
					"phase %d failed at %s: calls=%v counters=%+v err=%v",
					phase, stage, f.calls, counters, err,
				)
			}
		}
	}
}

func TestExternalProbePhaseStageCancellation(t *testing.T) {
	for _, phase := range []externalProbePhase{
		externalProbeInitial,
		externalProbeRecovered,
	} {
		stages := externalPhaseTestStages(phase)

		for i, stage := range stages {
			f := newExternalPhaseTestFixture(t, phase, true)

			ctx, cancel := context.WithCancel(t.Context())

			f.cancelAt = stage
			f.cancel = cancel

			counters, err := f.run(ctx)

			cancel()

			if !errors.Is(err, context.Canceled) ||
				counters != (receipt.Counters{}) ||
				!slices.Equal(f.calls, stages[:i+1]) {
				t.Fatalf(
					"phase %d cancelled at %s: calls=%v counters=%+v err=%v",
					phase, stage, f.calls, counters, err,
				)
			}
		}
	}
}

func TestExternalProbePhaseInvalidCounters(t *testing.T) {
	for _, phase := range []externalProbePhase{
		externalProbeInitial,
		externalProbeRecovered,
	} {
		valid := newExternalPhaseTestFixture(
			t, phase, false,
		).counters

		wrongCount := valid
		wrongCount.SentDatagrams++
		wrongCount.ReceivedDatagrams++

		unbalanced := valid
		unbalanced.ReceivedDatagrams++

		missingBytes := valid
		missingBytes.SentBytes = 0

		for _, invalid := range []receipt.Counters{
			{},
			wrongCount,
			unbalanced,
			missingBytes,
		} {
			f := newExternalPhaseTestFixture(t, phase, false)

			f.counters = invalid

			counters, err := f.run(t.Context())

			if !errors.Is(err, errInvalidDNSCounters) ||
				counters != (receipt.Counters{}) ||
				!slices.Equal(
					f.calls, externalPhaseTestStages(phase),
				) {
				t.Fatalf(
					"invalid counters: phase=%d counters=%+v err=%v",
					phase, counters, err,
				)
			}
		}
	}
}

func TestExternalProbePhaseZeroDNSCode(t *testing.T) {
	f := newExternalPhaseTestFixture(
		t, externalProbeRecovered, false,
	)

	f.settings.DNSRCode = 0

	counters, err := f.run(t.Context())

	if err != nil ||
		counters != f.counters ||
		!slices.Equal(f.calls, externalPhaseTestStages(f.phase)) {
		t.Fatalf(
			"valid zero DNS code: counters=%+v err=%v",
			counters, err,
		)
	}
}

func TestExternalProbePhaseCancelledBeforeStart(t *testing.T) {
	f := newExternalPhaseTestFixture(
		t, externalProbeInitial, false,
	)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	counters, err := f.run(ctx)

	if !errors.Is(err, context.Canceled) ||
		counters != (receipt.Counters{}) ||
		len(f.calls) != 0 {
		t.Fatalf(
			"cancelled phase: calls=%v counters=%+v err=%v",
			f.calls, counters, err,
		)
	}
}

func TestExternalProbePhaseInvalidSettings(t *testing.T) {
	changes := []func(*ExternalProbeSettings){
		func(s *ExternalProbeSettings) {
			s.Source = netip.Addr{}
		},
		func(s *ExternalProbeSettings) {
			s.Source = netip.MustParseAddr("::1")
		},
		func(s *ExternalProbeSettings) {
			s.TCPAllowed[0] = netip.AddrPort{}
		},
		func(s *ExternalProbeSettings) {
			s.TCPAllowed[1] = s.TCPAllowed[0]
		},
		func(s *ExternalProbeSettings) {
			s.TCPDenied = s.TCPAllowed[1]
		},
		func(s *ExternalProbeSettings) {
			s.UDPEcho = netip.AddrPort{}
		},
		func(s *ExternalProbeSettings) {
			s.UDPAllowed = s.UDPDenied
		},
		func(s *ExternalProbeSettings) {
			s.UDPDenied = netip.AddrPort{}
		},
		func(s *ExternalProbeSettings) {
			s.DNSRCode = 16
		},
	}

	for _, change := range changes {
		f := newExternalPhaseTestFixture(
			t, externalProbeInitial, false,
		)

		change(&f.settings)

		counters, err := f.run(t.Context())

		if err == nil ||
			counters != (receipt.Counters{}) ||
			len(f.calls) != 0 {
			t.Fatal("invalid external probe settings accepted")
		}
	}
}

func TestExternalProbePhaseInvalidMode(t *testing.T) {
	f := newExternalPhaseTestFixture(
		t, externalProbeInitial, false,
	)

	for _, phase := range []externalProbePhase{0, 255} {
		counters, err := runExternalProbePhaseWith(
			t.Context(),
			f.settings,
			phase,
			false,
			f.operations(),
		)

		if err == nil ||
			counters != (receipt.Counters{}) ||
			len(f.calls) != 0 {
			t.Fatal("invalid probe phase accepted")
		}
	}
}

func TestExternalProbePhaseInvalidDependencies(t *testing.T) {
	f := newExternalPhaseTestFixture(
		t, externalProbeInitial, false,
	)

	variants := []externalProbePhaseOperations{
		{},
		f.operations(),
		f.operations(),
		f.operations(),
		f.operations(),
	}

	variants[1].echo = nil
	variants[2].tcp = nil
	variants[3].denyUDP = nil
	variants[4].udpFlow = nil

	for _, ops := range variants {
		counters, err := runExternalProbePhaseWith(
			t.Context(),
			f.settings,
			f.phase,
			false,
			ops,
		)

		if err == nil ||
			counters != (receipt.Counters{}) ||
			len(f.calls) != 0 {
			t.Fatal("invalid probe dependencies accepted")
		}
	}
}
