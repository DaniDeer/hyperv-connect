package networkprobe

import (
	"context"
	"errors"
	"io"
	"math"
	"net"
	"syscall"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var errHeldObservationTestFailure = errors.New(
	"held flow observation test failed",
)

type heldObservationTestConn struct {
	net.Conn

	closes int
}

func (c *heldObservationTestConn) Close() error {
	c.closes++

	return nil
}

type heldObservationTestFixture struct {
	t    *testing.T
	flow *heldNetworkFlow
	tcp  *heldObservationTestConn
	udp  *heldObservationTestConn

	tcpPolls        int
	udpObservations int

	tcpClosed      bool
	udpUnavailable bool

	tcpErr error
	udpErr error

	udpCounters receipt.Counters

	cancel context.CancelFunc
}

func newHeldObservationTestFixture(
	t *testing.T,
) *heldObservationTestFixture {
	t.Helper()

	f := &heldObservationTestFixture{
		t:   t,
		tcp: &heldObservationTestConn{},
		udp: &heldObservationTestConn{},
		udpCounters: receipt.Counters{
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         33,
			ReceivedBytes:     49,
		},
	}

	f.flow = &heldNetworkFlow{
		tcp:      f.tcp,
		udp:      f.udp,
		rcode:    3,
		exchange: exchangeUDPDNS,
		counters: f.udpCounters,
	}

	return f
}

func (f *heldObservationTestFixture) poll(
	_ context.Context,
	conn net.Conn,
	window time.Duration,
) (bool, error) {
	f.t.Helper()
	f.tcpPolls++

	if conn != f.tcp || window != heldTCPPollWindow {
		f.t.Fatal("incorrect held TCP observation binding")
	}

	if f.cancel != nil {
		f.cancel()
	}

	return f.tcpClosed, f.tcpErr
}

func (f *heldObservationTestFixture) observe(
	_ context.Context,
	conn net.Conn,
	rcode uint8,
) (receipt.Counters, bool, error) {
	f.t.Helper()
	f.udpObservations++

	if conn != f.udp || rcode != 3 {
		f.t.Fatal("incorrect held UDP observation binding")
	}

	if f.cancel != nil {
		f.cancel()
	}

	return f.udpCounters, f.udpUnavailable, f.udpErr
}

func (f *heldObservationTestFixture) assertOwned() {
	f.t.Helper()

	if f.tcp.closes != 0 ||
		f.udp.closes != 0 ||
		f.flow.closed ||
		f.flow.tcp != f.tcp ||
		f.flow.udp != f.udp {
		f.t.Fatal("observation changed socket ownership")
	}
}

func TestHeldObservationBindingNativeTCP(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	conn := &heldTCPTestConn{
		readErr: io.EOF,
	}

	f.flow.tcp = conn

	before := f.flow.Counters()

	closed, err := f.flow.PollTCP(
		t.Context(),
		heldTCPPollWindow,
	)

	if err != nil ||
		!closed ||
		conn.reads != 1 ||
		f.flow.Counters() != before ||
		f.flow.tcp != conn {
		t.Fatalf("native TCP binding: closed=%v err=%v",
			closed, err)
	}
}

func TestHeldObservationBindingNativeUDP(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	conn := &heldUDPTestConn{
		writeErr: syscall.ECONNREFUSED,
	}

	f.flow.udp = conn

	before := f.flow.Counters()

	unavailable, err := f.flow.ObserveUDP(t.Context())

	if err != nil ||
		!unavailable ||
		conn.writes != 1 ||
		conn.reads != 0 ||
		f.flow.Counters() != before ||
		f.flow.udp != conn {
		t.Fatalf(
			"native UDP binding: unavailable=%v err=%v",
			unavailable, err,
		)
	}
}

func TestHeldObservationBindingTCPLive(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	before := f.flow.Counters()

	closed, err := f.flow.pollTCPWith(
		t.Context(),
		heldTCPPollWindow,
		f.poll,
	)

	if err != nil ||
		closed ||
		f.tcpPolls != 1 ||
		f.flow.Counters() != before {
		t.Fatalf("live TCP observation: closed=%v err=%v",
			closed, err)
	}

	f.assertOwned()
}

func TestHeldObservationBindingTCPClosed(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	f.tcpClosed = true

	before := f.flow.Counters()

	closed, err := f.flow.pollTCPWith(
		t.Context(),
		heldTCPPollWindow,
		f.poll,
	)

	if err != nil ||
		!closed ||
		f.tcpPolls != 1 ||
		f.flow.Counters() != before {
		t.Fatalf("closed TCP observation: closed=%v err=%v",
			closed, err)
	}

	f.assertOwned()
}

func TestHeldObservationBindingTCPFailure(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	f.tcpClosed = true
	f.tcpErr = errHeldObservationTestFailure

	closed, err := f.flow.pollTCPWith(
		t.Context(),
		heldTCPPollWindow,
		f.poll,
	)

	if closed ||
		!errors.Is(err, errHeldObservationTestFailure) ||
		f.tcpPolls != 1 {
		t.Fatalf("failed TCP observation: closed=%v err=%v",
			closed, err)
	}

	f.assertOwned()
}

func TestHeldObservationBindingUDPExchange(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	unavailable, err := f.flow.observeUDPWith(
		t.Context(),
		f.observe,
	)

	expected := receipt.Counters{
		SentDatagrams:     2,
		ReceivedDatagrams: 2,
		SentBytes:         66,
		ReceivedBytes:     98,
	}

	if err != nil ||
		unavailable ||
		f.udpObservations != 1 ||
		f.flow.Counters() != expected {
		t.Fatalf(
			"successful UDP observation: counters=%+v unavailable=%v err=%v",
			f.flow.Counters(), unavailable, err,
		)
	}

	f.assertOwned()
}

func TestHeldObservationBindingUDPUnavailable(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	f.udpCounters = receipt.Counters{}
	f.udpUnavailable = true

	before := f.flow.Counters()

	unavailable, err := f.flow.observeUDPWith(
		t.Context(),
		f.observe,
	)

	if err != nil ||
		!unavailable ||
		f.udpObservations != 1 ||
		f.flow.Counters() != before {
		t.Fatalf(
			"unavailable UDP observation: unavailable=%v err=%v",
			unavailable, err,
		)
	}

	f.assertOwned()
}

func TestHeldObservationBindingUDPFailure(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	f.udpErr = errHeldObservationTestFailure
	f.udpUnavailable = true

	before := f.flow.Counters()

	unavailable, err := f.flow.observeUDPWith(
		t.Context(),
		f.observe,
	)

	if unavailable ||
		!errors.Is(err, errHeldObservationTestFailure) ||
		f.udpObservations != 1 ||
		f.flow.Counters() != before {
		t.Fatalf(
			"failed UDP observation: unavailable=%v err=%v",
			unavailable, err,
		)
	}

	f.assertOwned()
}

func TestHeldObservationBindingInconsistentUDPOutcome(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	f.udpUnavailable = true

	before := f.flow.Counters()

	unavailable, err := f.flow.observeUDPWith(
		t.Context(),
		f.observe,
	)

	if unavailable ||
		!errors.Is(err, errInvalidDNSCounters) ||
		f.flow.Counters() != before {
		t.Fatalf(
			"inconsistent UDP outcome: unavailable=%v err=%v",
			unavailable, err,
		)
	}

	f.assertOwned()
}

func TestHeldObservationBindingInvalidUDPCounters(t *testing.T) {
	for _, counters := range []receipt.Counters{
		{},
		{
			SentDatagrams:     2,
			ReceivedDatagrams: 1,
			SentBytes:         66,
			ReceivedBytes:     49,
		},
		{
			SentDatagrams:     2,
			ReceivedDatagrams: 2,
			SentBytes:         66,
			ReceivedBytes:     98,
		},
	} {
		f := newHeldObservationTestFixture(t)

		before := f.flow.Counters()

		f.udpCounters = counters

		unavailable, err := f.flow.observeUDPWith(
			t.Context(),
			f.observe,
		)

		if unavailable ||
			!errors.Is(err, errInvalidDNSCounters) ||
			f.flow.Counters() != before {
			t.Fatalf(
				"invalid exchange counters: unavailable=%v err=%v",
				unavailable, err,
			)
		}

		f.assertOwned()
	}
}

func TestHeldObservationBindingCounterOverflow(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	f.flow.counters.SentBytes = math.MaxInt64

	before := f.flow.Counters()

	unavailable, err := f.flow.observeUDPWith(
		t.Context(),
		f.observe,
	)

	if unavailable ||
		!errors.Is(err, errInvalidDNSCounters) ||
		f.flow.Counters() != before {
		t.Fatalf(
			"overflowing counters: unavailable=%v err=%v",
			unavailable, err,
		)
	}

	f.assertOwned()
}

func TestHeldObservationBindingCancelledBeforeStart(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	closed, tcpErr := f.flow.pollTCPWith(
		ctx,
		heldTCPPollWindow,
		f.poll,
	)

	unavailable, udpErr := f.flow.observeUDPWith(
		ctx,
		f.observe,
	)

	if closed ||
		unavailable ||
		!errors.Is(tcpErr, context.Canceled) ||
		!errors.Is(udpErr, context.Canceled) ||
		f.tcpPolls != 0 ||
		f.udpObservations != 0 {
		t.Fatalf(
			"cancelled observations: tcp=%v udp=%v",
			tcpErr, udpErr,
		)
	}

	f.assertOwned()
}

func TestHeldObservationBindingTCPCancellation(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.cancel = cancel
	f.tcpClosed = true

	closed, err := f.flow.pollTCPWith(
		ctx,
		heldTCPPollWindow,
		f.poll,
	)

	if closed || !errors.Is(err, context.Canceled) {
		t.Fatalf(
			"cancelled TCP outcome: closed=%v err=%v",
			closed, err,
		)
	}

	f.assertOwned()
}

func TestHeldObservationBindingUDPCancellation(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.cancel = cancel

	before := f.flow.Counters()

	unavailable, err := f.flow.observeUDPWith(
		ctx,
		f.observe,
	)

	if unavailable ||
		!errors.Is(err, context.Canceled) ||
		f.flow.Counters() != before {
		t.Fatalf(
			"cancelled UDP outcome: unavailable=%v err=%v",
			unavailable, err,
		)
	}

	f.assertOwned()
}

func TestHeldObservationBindingClosedFlow(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	if err := f.flow.Close(); err != nil {
		t.Fatal(err)
	}

	closed, tcpErr := f.flow.pollTCPWith(
		t.Context(),
		heldTCPPollWindow,
		f.poll,
	)

	unavailable, udpErr := f.flow.observeUDPWith(
		t.Context(),
		f.observe,
	)

	if closed ||
		unavailable ||
		tcpErr == nil ||
		udpErr == nil ||
		f.tcpPolls != 0 ||
		f.udpObservations != 0 ||
		f.tcp.closes != 1 ||
		f.udp.closes != 1 {
		t.Fatal("observation operated on a closed flow")
	}
}

func TestHeldObservationBindingInvalidDependencies(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	var missing *heldNetworkFlow

	for _, flow := range []*heldNetworkFlow{
		nil,
		missing,
		{},
	} {
		closed, err := flow.PollTCP(
			t.Context(),
			heldTCPPollWindow,
		)

		if closed || err == nil {
			t.Fatal("invalid TCP flow accepted")
		}

		unavailable, err := flow.ObserveUDP(t.Context())

		if unavailable || err == nil {
			t.Fatal("invalid UDP flow accepted")
		}
	}

	closed, err := f.flow.pollTCPWith(
		t.Context(),
		heldTCPPollWindow,
		nil,
	)

	if closed || err == nil {
		t.Fatal("missing TCP dependency accepted")
	}

	unavailable, err := f.flow.observeUDPWith(
		t.Context(),
		nil,
	)

	if unavailable || err == nil {
		t.Fatal("missing UDP dependency accepted")
	}

	for _, window := range []time.Duration{
		0,
		-time.Second,
		heldTCPPollWindow + time.Second,
	} {
		closed, err := f.flow.pollTCPWith(
			t.Context(),
			window,
			f.poll,
		)

		if closed || err == nil {
			t.Fatal("invalid TCP observation window accepted")
		}
	}

	if f.tcpPolls != 0 || f.udpObservations != 0 {
		t.Fatal("invalid contract performed observation")
	}

	f.assertOwned()
}
