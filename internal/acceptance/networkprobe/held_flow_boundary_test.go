package networkprobe

import (
	"context"
	"errors"
	"io"
	"math"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestHeldFlowProbeKeepaliveOverflow(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	f.counters.SentBytes = math.MaxInt64

	flow, err := f.open(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, flow)

	initial := flow.Counters()

	f.counters = receipt.Counters{
		SentDatagrams:     1,
		ReceivedDatagrams: 1,
		SentBytes:         33,
		ReceivedBytes:     49,
	}

	err = flow.Keepalive(t.Context())

	if !errors.Is(err, errInvalidDNSCounters) ||
		flow.Counters() != initial {
		t.Fatalf("overflow changed held flow counters: %v", err)
	}
}

func TestHeldFlowProbeInvalidKeepaliveCounters(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	flow, err := f.open(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, flow)

	initial := flow.Counters()

	f.counters = receipt.Counters{}

	err = flow.Keepalive(t.Context())

	if !errors.Is(err, errInvalidDNSCounters) ||
		flow.Counters() != initial {
		t.Fatalf("invalid keepalive changed counters: %v", err)
	}
}

func TestHeldFlowProbeCancelledKeepalive(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	flow, err := f.open(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, flow)

	initial := flow.Counters()
	calls := len(f.calls)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err = flow.Keepalive(ctx)

	if !errors.Is(err, context.Canceled) ||
		flow.Counters() != initial ||
		len(f.calls) != calls {
		t.Fatalf("cancelled keepalive changed flow state: %v", err)
	}
}

func TestHeldFlowProbeInconsistentAcquisition(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	flow, err := openHeldNetworkFlowWith(
		t.Context(),
		f.source,
		f.tcpTarget,
		f.udpTarget,
		3,
		f.acquireTCP,
		func(context.Context, netip.Addr, netip.AddrPort) (net.Conn, error) {
			return f.udp, errHeldFlowTestFailure
		},
		f.exchange,
	)

	if !errors.Is(err, errHeldFlowTestFailure) ||
		flow != nil ||
		f.tcp.closed != 1 ||
		f.udp.closed != 1 {
		t.Fatalf("inconsistent held flow acquisition: %v", err)
	}
}

func TestHeldFlowProbeAliasedSocket(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	flow, err := openHeldNetworkFlowWith(
		t.Context(),
		f.source,
		f.tcpTarget,
		f.udpTarget,
		3,
		f.acquireTCP,
		func(context.Context, netip.Addr, netip.AddrPort) (net.Conn, error) {
			return f.tcp, nil
		},
		f.exchange,
	)

	if !errors.Is(err, errInvalidProbeSocket) ||
		flow != nil ||
		f.tcp.closed != 1 ||
		f.udp.closed != 0 {
		t.Fatalf("aliased held socket error = %v", err)
	}
}

func TestHeldFlowProbeCombinedInitialFailure(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	f.exchangeErr = errHeldFlowTestFailure
	f.tcp.closeErr = errHeldFlowTestTCP
	f.udp.closeErr = errHeldFlowTestUDP

	flow, err := f.open(t.Context())

	if !errors.Is(err, errHeldFlowTestFailure) ||
		!errors.Is(err, errHeldFlowTestTCP) ||
		!errors.Is(err, errHeldFlowTestUDP) ||
		flow != nil ||
		f.tcp.closed != 1 ||
		f.udp.closed != 1 {
		t.Fatalf("combined initial held flow failure: %v", err)
	}
}

func TestHeldFlowProbeNativeLifecycle(t *testing.T) {
	tcpListener, err := net.ListenTCP(
		"tcp4",
		&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)},
	)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, tcpListener)

	if err := tcpListener.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}

	udpListener := newUDPProbeListener(t)

	tcpTarget, err := netip.ParseAddrPort(tcpListener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	udpTarget, err := netip.ParseAddrPort(udpListener.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan udpNativeFlowTestResult, 1)

	go func() {
		counters, err := serveUDPFlowTest(udpListener, 2)
		done <- udpNativeFlowTestResult{counters: counters, err: err}
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	flow, err := openHeldNetworkFlow(
		ctx,
		netip.MustParseAddr("127.0.0.1"),
		tcpTarget,
		udpTarget,
		3,
	)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, flow)

	server, err := tcpListener.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, server)

	if err := flow.Keepalive(ctx); err != nil {
		t.Fatal(err)
	}

	observed := <-done

	if observed.err != nil {
		t.Fatal(observed.err)
	}

	if flow.Counters() != observed.counters ||
		flow.Counters().ReceivedDatagrams != 2 {
		t.Fatalf("observed counters = %+v, held counters = %+v",
			observed.counters, flow.Counters())
	}

	if err := flow.Close(); err != nil {
		t.Fatal(err)
	}

	if err := server.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	var trailing [1]byte

	n, err := server.Read(trailing[:])

	if n != 0 || !errors.Is(err, io.EOF) {
		t.Fatal("held TCP connection was not released")
	}

	if flow.Counters() != observed.counters {
		t.Fatal("completed native counters lost during cleanup")
	}
}
