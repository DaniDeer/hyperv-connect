package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

type udpFlowTestFixture struct {
	t              *testing.T
	socket         *udpProbeTestFixture
	calls          []string
	exchanges      int
	failAt         int
	exchangeErr    error
	waitErr        error
	invalidCounter bool
}

func newUDPFlowTestFixture(t *testing.T) *udpFlowTestFixture {
	t.Helper()

	return &udpFlowTestFixture{
		t:      t,
		socket: newUDPProbeTestFixture(t),
	}
}

func (f *udpFlowTestFixture) dial(
	ctx context.Context,
	network string,
	source netip.Addr,
	target netip.AddrPort,
) (net.Conn, error) {
	f.calls = append(f.calls, "dial")

	return f.socket.dial(ctx, network, source, target)
}

func (f *udpFlowTestFixture) exchange(
	_ context.Context,
	conn net.Conn,
	name string,
	rcode uint8,
	address netip.Addr,
) (receipt.Counters, error) {
	f.t.Helper()

	f.calls = append(f.calls, "exchange")
	f.exchanges++

	if conn != f.socket.conn ||
		f.socket.conn.closed != 0 ||
		name != "example.invalid" ||
		rcode != 3 ||
		address.IsValid() {
		f.t.Fatal("incorrect UDP flow exchange identity")
	}

	if f.exchanges == f.failAt {
		return receipt.Counters{}, f.exchangeErr
	}

	if f.invalidCounter {
		return receipt.Counters{}, nil
	}

	return probeDNSExchangeCounters(), nil
}

func (f *udpFlowTestFixture) wait(
	_ context.Context,
	delay time.Duration,
) error {
	f.t.Helper()

	f.calls = append(f.calls, "wait")

	if delay != 65*time.Second ||
		f.socket.conn.closed != 0 ||
		f.socket.dials != 1 {
		f.t.Fatal("incorrect UDP idle observation contract")
	}

	return f.waitErr
}

func (f *udpFlowTestFixture) run(
	ctx context.Context,
	observeIdle bool,
) (receipt.Counters, error) {
	return probeUDPFlowWith(
		ctx,
		f.socket.source,
		f.socket.target,
		3,
		observeIdle,
		f.dial,
		f.exchange,
		f.wait,
	)
}

func TestUDPFlowProbeTimingContract(t *testing.T) {
	if udpIdleTimeout != 60*time.Second ||
		udpIdleGrace != 5*time.Second ||
		udpInitialExchangeCount != 3 ||
		udpRecoveredExchangeCount != 1 ||
		udpFlowDNSName != "example.invalid" {
		t.Fatal("UDP flow timing contract changed")
	}
}

func TestUDPFlowProbeInitialValid(t *testing.T) {
	f := newUDPFlowTestFixture(t)

	counters, err := f.run(t.Context(), true)

	expected := receipt.Counters{
		SentDatagrams:     4,
		ReceivedDatagrams: 4,
		SentBytes:         132,
		ReceivedBytes:     196,
	}

	order := []string{
		"dial",
		"exchange",
		"exchange",
		"exchange",
		"wait",
		"exchange",
	}

	if err != nil ||
		counters != expected ||
		!slices.Equal(f.calls, order) ||
		f.socket.dials != 1 ||
		f.socket.conn.closed != 1 {
		t.Fatalf("initial flow: calls=%v counters=%+v err=%v",
			f.calls, counters, err)
	}
}

func TestUDPFlowProbeRecoveredValid(t *testing.T) {
	f := newUDPFlowTestFixture(t)

	counters, err := f.run(t.Context(), false)

	if err != nil ||
		counters != probeDNSExchangeCounters() ||
		!slices.Equal(f.calls, []string{"dial", "exchange"}) ||
		f.socket.dials != 1 ||
		f.socket.conn.closed != 1 {
		t.Fatalf("recovered flow: calls=%v counters=%+v err=%v",
			f.calls, counters, err)
	}
}

func TestUDPFlowProbeExchangeFailure(t *testing.T) {
	for _, failure := range []int{1, 2, 3, 4} {
		f := newUDPFlowTestFixture(t)

		f.failAt = failure
		f.exchangeErr = errProbeSocketTestFailure

		counters, err := f.run(t.Context(), true)

		if counters != (receipt.Counters{}) ||
			!errors.Is(err, errProbeSocketTestFailure) ||
			f.exchanges != failure ||
			f.socket.dials != 1 ||
			f.socket.conn.closed != 1 {
			t.Errorf("failure at exchange %d: %+v, %v",
				failure, counters, err)
		}

		if slices.Contains(f.calls, "wait") != (failure == 4) {
			t.Errorf("unexpected idle observation at failure %d", failure)
		}
	}
}

func TestUDPFlowProbeIdleWaitFailure(t *testing.T) {
	f := newUDPFlowTestFixture(t)

	f.waitErr = context.Canceled

	counters, err := f.run(t.Context(), true)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, context.Canceled) ||
		f.exchanges != 3 ||
		f.socket.conn.closed != 1 {
		t.Fatalf("failed idle observation: %+v, %v", counters, err)
	}
}

func TestUDPFlowProbeCancellationAfterIdle(t *testing.T) {
	f := newUDPFlowTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	wait := func(_ context.Context, delay time.Duration) error {
		if delay != 65*time.Second {
			t.Fatal("incorrect idle observation duration")
		}

		cancel()

		return nil
	}

	counters, err := probeUDPFlowWith(
		ctx,
		f.socket.source,
		f.socket.target,
		3,
		true,
		f.dial,
		f.exchange,
		wait,
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, context.Canceled) ||
		f.exchanges != 3 ||
		f.socket.conn.closed != 1 {
		t.Fatalf("cancelled idle observation: %+v, %v", counters, err)
	}
}

func TestUDPFlowProbeInvalidCounters(t *testing.T) {
	f := newUDPFlowTestFixture(t)
	f.invalidCounter = true

	counters, err := f.run(t.Context(), true)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errInvalidDNSCounters) ||
		f.exchanges != 1 ||
		f.socket.conn.closed != 1 {
		t.Fatalf("invalid counters accepted: %+v, %v", counters, err)
	}
}

func TestUDPFlowProbeCloseFailure(t *testing.T) {
	f := newUDPFlowTestFixture(t)
	f.socket.conn.closeErr = errProbeSocketTestFailure

	counters, err := f.run(t.Context(), true)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errProbeSocketTestFailure) ||
		f.exchanges != 4 ||
		f.socket.conn.closed != 1 {
		t.Fatalf("cleanup failure: %+v, %v", counters, err)
	}
}

func TestUDPFlowProbeCancelledBeforeAcquisition(t *testing.T) {
	f := newUDPFlowTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	counters, err := f.run(ctx, true)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, context.Canceled) ||
		len(f.calls) != 0 {
		t.Fatalf("cancelled flow acquisition: %+v, %v", counters, err)
	}
}

func TestUDPFlowProbeInvalidResponseCode(t *testing.T) {
	f := newUDPFlowTestFixture(t)

	counters, err := probeUDPFlowWith(
		t.Context(),
		f.socket.source,
		f.socket.target,
		16,
		true,
		f.dial,
		f.exchange,
		f.wait,
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errInvalidDNSProbe) ||
		len(f.calls) != 0 {
		t.Fatalf("invalid response code accepted: %+v, %v", counters, err)
	}
}
