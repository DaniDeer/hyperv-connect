package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var (
	errHeldFlowTestFailure = errors.New("held flow operation failed")
	errHeldFlowTestTCP     = errors.New("held TCP close failed")
	errHeldFlowTestUDP     = errors.New("held UDP close failed")
)

type heldFlowTestConn struct {
	net.Conn

	name     string
	calls    *[]string
	closed   int
	closeErr error
}

func (c *heldFlowTestConn) Close() error {
	c.closed++
	*c.calls = append(*c.calls, "close_"+c.name)

	return c.closeErr
}

type heldFlowTestFixture struct {
	t           *testing.T
	source      netip.Addr
	tcpTarget   netip.AddrPort
	udpTarget   netip.AddrPort
	tcp         *heldFlowTestConn
	udp         *heldFlowTestConn
	calls       []string
	tcpErr      error
	udpErr      error
	exchangeErr error
	counters    receipt.Counters
}

func newHeldFlowTestFixture(t *testing.T) *heldFlowTestFixture {
	t.Helper()

	f := &heldFlowTestFixture{
		t:         t,
		source:    netip.MustParseAddr("192.0.2.2"),
		tcpTarget: netip.MustParseAddrPort("192.0.2.10:9001"),
		udpTarget: netip.MustParseAddrPort("192.0.2.10:53"),
		counters: receipt.Counters{
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         33,
			ReceivedBytes:     49,
		},
	}

	f.tcp = &heldFlowTestConn{name: "tcp", calls: &f.calls}
	f.udp = &heldFlowTestConn{name: "udp", calls: &f.calls}

	return f
}

func (f *heldFlowTestFixture) acquireTCP(
	_ context.Context,
	source netip.Addr,
	target netip.AddrPort,
) (net.Conn, error) {
	f.calls = append(f.calls, "acquire_tcp")

	if source != f.source || target != f.tcpTarget {
		f.t.Error("unexpected held TCP endpoint")
	}

	if f.tcpErr != nil {
		return nil, f.tcpErr
	}

	return f.tcp, nil
}

func (f *heldFlowTestFixture) acquireUDP(
	_ context.Context,
	source netip.Addr,
	target netip.AddrPort,
) (net.Conn, error) {
	f.calls = append(f.calls, "acquire_udp")

	if source != f.source || target != f.udpTarget {
		f.t.Error("unexpected held UDP endpoint")
	}

	if f.udpErr != nil {
		return nil, f.udpErr
	}

	return f.udp, nil
}

func (f *heldFlowTestFixture) exchange(
	_ context.Context,
	conn net.Conn,
	name string,
	rcode uint8,
	address netip.Addr,
) (receipt.Counters, error) {
	f.calls = append(f.calls, "exchange")

	if conn != f.udp ||
		f.tcp.closed != 0 ||
		f.udp.closed != 0 ||
		name != "example.invalid" ||
		rcode != 3 ||
		address.IsValid() {
		f.t.Error("unexpected held DNS exchange")
	}

	return f.counters, f.exchangeErr
}

func (f *heldFlowTestFixture) open(ctx context.Context) (*heldNetworkFlow, error) {
	return openHeldNetworkFlowWith(
		ctx,
		f.source,
		f.tcpTarget,
		f.udpTarget,
		3,
		f.acquireTCP,
		f.acquireUDP,
		f.exchange,
	)
}

func TestHeldFlowProbeAcquisition(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	flow, err := f.open(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if flow == nil ||
		flow.Counters() != f.counters ||
		!slices.Equal(f.calls, []string{
			"acquire_tcp", "acquire_udp", "exchange",
		}) {
		t.Fatal("invalid held flow acquisition")
	}

	if err := flow.Close(); err != nil {
		t.Fatal(err)
	}

	if f.tcp.closed != 1 || f.udp.closed != 1 {
		t.Fatal("held socket ownership not released")
	}
}

func TestHeldFlowProbeKeepalive(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	flow, err := f.open(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if err := flow.Keepalive(t.Context()); err != nil {
		t.Fatal(err)
	}

	want := receipt.Counters{
		SentDatagrams:     2,
		ReceivedDatagrams: 2,
		SentBytes:         66,
		ReceivedBytes:     98,
	}

	if flow.Counters() != want ||
		!slices.Equal(f.calls, []string{
			"acquire_tcp", "acquire_udp", "exchange", "exchange",
		}) {
		t.Fatalf("held flow counters = %+v", flow.Counters())
	}

	if err := flow.Close(); err != nil {
		t.Fatal(err)
	}

	if flow.Counters() != want {
		t.Fatal("completed counters lost during cleanup")
	}
}

func TestHeldFlowProbeFailedKeepalive(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	flow, err := f.open(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	initial := flow.Counters()

	f.exchangeErr = errHeldFlowTestFailure

	err = flow.Keepalive(t.Context())

	if !errors.Is(err, errHeldFlowTestFailure) ||
		flow.Counters() != initial {
		t.Fatalf("failed keepalive changed counters: %v", err)
	}

	if err := flow.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestHeldFlowProbeInvalidCounters(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	f.counters = receipt.Counters{}

	flow, err := f.open(t.Context())

	if !errors.Is(err, errInvalidDNSCounters) ||
		flow != nil ||
		f.tcp.closed != 1 ||
		f.udp.closed != 1 {
		t.Fatalf("invalid initial counters accepted: %v", err)
	}
}

func TestHeldFlowProbeAcquisitionFailure(t *testing.T) {
	for _, tcpFailure := range []bool{true, false} {
		f := newHeldFlowTestFixture(t)

		if tcpFailure {
			f.tcpErr = errHeldFlowTestFailure
		} else {
			f.udpErr = errHeldFlowTestFailure
		}

		flow, err := f.open(t.Context())

		if !errors.Is(err, errHeldFlowTestFailure) || flow != nil {
			t.Fatalf("failed held flow acquisition: %v", err)
		}

		wantTCPClosed := 1

		if tcpFailure {
			wantTCPClosed = 0
		}

		if f.tcp.closed != wantTCPClosed || f.udp.closed != 0 {
			t.Fatal("incorrect acquisition failure cleanup")
		}
	}
}

func TestHeldFlowProbeInitialExchangeFailure(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	f.exchangeErr = errHeldFlowTestFailure

	flow, err := f.open(t.Context())

	if !errors.Is(err, errHeldFlowTestFailure) ||
		flow != nil ||
		f.tcp.closed != 1 ||
		f.udp.closed != 1 {
		t.Fatalf("initial exchange failure: %v", err)
	}
}

func TestHeldFlowProbeCloseErrors(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	flow, err := f.open(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	f.tcp.closeErr = errHeldFlowTestTCP
	f.udp.closeErr = errHeldFlowTestUDP

	for range 2 {
		err := flow.Close()

		if !errors.Is(err, errHeldFlowTestTCP) ||
			!errors.Is(err, errHeldFlowTestUDP) {
			t.Fatalf("combined held flow cleanup failure: %v", err)
		}
	}

	if f.tcp.closed != 1 || f.udp.closed != 1 {
		t.Fatal("held flow cleanup was repeated")
	}
}

func TestHeldFlowProbeClosedFlow(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	flow, err := f.open(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if err := flow.Close(); err != nil {
		t.Fatal(err)
	}

	calls := len(f.calls)

	err = flow.Keepalive(t.Context())

	if !errors.Is(err, errInvalidProbeSocket) ||
		len(f.calls) != calls {
		t.Fatalf("closed flow permitted keepalive: %v", err)
	}

	if err := flow.Close(); err != nil {
		t.Fatal(err)
	}

	if f.tcp.closed != 1 || f.udp.closed != 1 {
		t.Fatal("closed flow acquired additional cleanup ownership")
	}
}

func TestHeldFlowProbeCancelledBeforeStart(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	flow, err := f.open(ctx)

	if !errors.Is(err, context.Canceled) ||
		flow != nil ||
		len(f.calls) != 0 {
		t.Fatalf("cancelled held flow acquisition: %v", err)
	}
}

func TestHeldFlowProbeCancellationAfterExchange(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	flow, err := openHeldNetworkFlowWith(
		ctx, f.source, f.tcpTarget, f.udpTarget, 3,
		f.acquireTCP, f.acquireUDP,
		func(
			ctx context.Context,
			conn net.Conn,
			name string,
			rcode uint8,
			address netip.Addr,
		) (receipt.Counters, error) {
			counters, err := f.exchange(ctx, conn, name, rcode, address)
			cancel()

			return counters, err
		},
	)

	if !errors.Is(err, context.Canceled) ||
		flow != nil ||
		f.tcp.closed != 1 ||
		f.udp.closed != 1 {
		t.Fatalf("cancelled initial exchange: %v", err)
	}
}

func TestHeldFlowProbeInvalidDNSCode(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	flow, err := openHeldNetworkFlowWith(
		t.Context(), f.source, f.tcpTarget, f.udpTarget, 16,
		f.acquireTCP, f.acquireUDP, f.exchange,
	)

	if !errors.Is(err, errInvalidDNSProbe) ||
		flow != nil ||
		len(f.calls) != 0 {
		t.Fatalf("invalid held flow DNS response code: %v", err)
	}
}

func TestHeldFlowProbeInvalidDependencies(t *testing.T) {
	f := newHeldFlowTestFixture(t)

	flow, err := openHeldNetworkFlowWith(
		t.Context(), f.source, f.tcpTarget, f.udpTarget, 3,
		f.acquireTCP, f.acquireUDP, nil,
	)

	if !errors.Is(err, errInvalidProbeSocket) ||
		flow != nil ||
		len(f.calls) != 0 {
		t.Fatalf("invalid held flow dependencies: %v", err)
	}
}
