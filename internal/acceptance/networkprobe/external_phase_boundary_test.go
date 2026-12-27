package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestExternalProbePhaseCombinedFailure(t *testing.T) {
	f := newExternalPhaseTestFixture(
		t, externalProbeInitial, false,
	)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.failAt = "tcp_second"
	f.cancelAt = "tcp_second"
	f.cancel = cancel

	counters, err := f.run(ctx)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errExternalPhaseTestFailure) ||
		!errors.Is(err, context.Canceled) ||
		len(f.calls) != 3 {
		t.Fatalf(
			"combined phase failure: calls=%v counters=%+v err=%v",
			f.calls, counters, err,
		)
	}
}

func TestExternalProbePhaseRecoveredInvalidSettings(t *testing.T) {
	f := newExternalPhaseTestFixture(
		t, externalProbeRecovered, false,
	)

	f.settings.TCPDenied = f.settings.TCPAllowed[0]

	counters, err := f.run(t.Context())

	if !errors.Is(err, errExternalProbePhaseUnavailable) ||
		counters != (receipt.Counters{}) ||
		len(f.calls) != 0 {
		t.Fatalf(
			"invalid recovered plan: counters=%+v err=%v",
			counters, err,
		)
	}
}

func TestExternalProbePhaseExpiredDeadline(t *testing.T) {
	f := newExternalPhaseTestFixture(
		t, externalProbeInitial, false,
	)

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	counters, err := f.run(ctx)

	if !errors.Is(err, context.DeadlineExceeded) ||
		counters != (receipt.Counters{}) ||
		len(f.calls) != 0 {
		t.Fatalf(
			"expired phase: calls=%v counters=%+v err=%v",
			f.calls, counters, err,
		)
	}
}

func TestExternalProbePhaseNativeInvalidConfiguration(t *testing.T) {
	for _, run := range []func(
		context.Context,
		ExternalProbeSettings,
		bool,
	) (receipt.Counters, error){
		RunInitial,
		RunRecovered,
	} {
		counters, err := run(
			t.Context(),
			ExternalProbeSettings{},
			false,
		)

		if !errors.Is(err, errExternalProbePhaseUnavailable) ||
			counters != (receipt.Counters{}) {
			t.Fatalf(
				"invalid native configuration: counters=%+v err=%v",
				counters, err,
			)
		}
	}
}

func TestExternalProbePhaseNativeCancelled(t *testing.T) {
	f := newExternalPhaseTestFixture(
		t, externalProbeInitial, false,
	)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	for _, run := range []func(
		context.Context,
		ExternalProbeSettings,
		bool,
	) (receipt.Counters, error){
		RunInitial,
		RunRecovered,
	} {
		counters, err := run(
			ctx,
			f.settings,
			false,
		)

		if !errors.Is(err, context.Canceled) ||
			counters != (receipt.Counters{}) {
			t.Fatalf(
				"cancelled native phase: counters=%+v err=%v",
				counters, err,
			)
		}
	}
}

func newExternalPhaseTestTCPListener(
	t *testing.T,
) *net.TCPListener {
	t.Helper()

	listener, err := net.ListenTCP(
		"tcp4",
		&net.TCPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, listener)

	if err := listener.SetDeadline(
		time.Now().Add(2 * time.Second),
	); err != nil {
		t.Fatal(err)
	}

	return listener
}

func TestExternalProbePhaseNativeRecovered(t *testing.T) {
	first := newExternalPhaseTestTCPListener(t)
	second := newExternalPhaseTestTCPListener(t)
	udp := newUDPProbeListener(t)

	f := newExternalPhaseTestFixture(
		t, externalProbeRecovered, false,
	)

	settings := f.settings

	settings.Source = netip.MustParseAddr("127.0.0.1")

	settings.TCPAllowed = [2]netip.AddrPort{
		first.Addr().(*net.TCPAddr).AddrPort(),
		second.Addr().(*net.TCPAddr).AddrPort(),
	}

	settings.UDPAllowed = netip.MustParseAddrPort(
		udp.LocalAddr().String(),
	)

	result := make(chan udpNativeFlowTestResult, 1)

	go func() {
		counters, err := serveUDPFlowTest(udp, 1)

		result <- udpNativeFlowTestResult{
			counters: counters,
			err:      err,
		}
	}()

	ctx, cancel := context.WithTimeout(
		t.Context(),
		2*time.Second,
	)
	defer cancel()

	counters, err := RunRecovered(
		ctx,
		settings,
		false,
	)

	if err != nil ||
		!validSingleDNSExchange(counters) {
		t.Fatalf(
			"native recovered phase: counters=%+v err=%v",
			counters, err,
		)
	}

	for _, listener := range []*net.TCPListener{
		first, second,
	} {
		conn, err := listener.AcceptTCP()

		if err != nil {
			t.Fatal(err)
		}

		closeProbeTestResource(t, conn)

		peer, ok := conn.RemoteAddr().(*net.TCPAddr)

		if !ok ||
			peer.AddrPort().Addr() != settings.Source {
			t.Fatal("TCP probe used unexpected source address")
		}
	}

	select {
	case observed := <-result:
		if observed.err != nil ||
			observed.counters != counters {
			t.Fatalf(
				"independent UDP counters: observed=%+v actual=%+v",
				observed, counters,
			)
		}

	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
