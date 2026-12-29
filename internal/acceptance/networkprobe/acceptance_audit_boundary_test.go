package networkprobe

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

type bandwidthAuditDeadlineConn struct {
	net.Conn

	readDeadlineErr error
	setups          atomic.Int32
	resets          atomic.Int32
	readDeadlines   atomic.Int32
	reads           atomic.Int32
	closes          atomic.Int32
}

func (conn *bandwidthAuditDeadlineConn) SetDeadline(
	deadline time.Time,
) error {
	if deadline.IsZero() {
		conn.resets.Add(1)
	} else {
		conn.setups.Add(1)
	}

	return nil
}

func (conn *bandwidthAuditDeadlineConn) SetReadDeadline(
	time.Time,
) error {
	conn.readDeadlines.Add(1)

	return conn.readDeadlineErr
}

func (conn *bandwidthAuditDeadlineConn) Read(
	[]byte,
) (int, error) {
	conn.reads.Add(1)

	return 0, io.EOF
}

func (conn *bandwidthAuditDeadlineConn) Close() error {
	conn.closes.Add(1)

	return nil
}

func TestAcceptanceAuditBoundaryTCPReadDeadlineFailure(t *testing.T) {
	expected := errors.New("read deadline setup failed")

	conn := &bandwidthAuditDeadlineConn{
		readDeadlineErr: expected,
	}

	err := verifyExternalCapacityTCP(t.Context(), conn)

	if !errors.Is(err, expected) {
		t.Fatalf("read deadline failure lost: %v", err)
	}

	if conn.setups.Load() != 1 ||
		conn.resets.Load() != 1 ||
		conn.readDeadlines.Load() != 1 ||
		conn.reads.Load() != 0 ||
		conn.closes.Load() != 0 {
		t.Fatal("deadline failure violated borrowed socket ownership")
	}
}

func TestAcceptanceAuditBoundaryUDPDNSMissingDependencies(t *testing.T) {
	for _, name := range []string{
		"context",
		"connection",
		"entropy",
	} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()

			socket := &udpProbeTestConn{}

			var conn net.Conn = socket
			var entropy io.Reader = bytes.NewReader(
				[]byte{0x12, 0x34},
			)

			switch name {
			case "context":
				var missing context.Context

				ctx = missing

			case "connection":
				conn = nil

			case "entropy":
				entropy = nil
			}

			counters, err := exchangeUDPDNSWith(
				ctx,
				conn,
				"example.invalid",
				3,
				netip.Addr{},
				entropy,
			)

			if !errors.Is(err, errInvalidProbeSocket) ||
				counters != (receipt.Counters{}) ||
				socket.reads != 0 ||
				socket.writes != 0 ||
				socket.closed != 0 {
				t.Fatalf(
					"invalid UDP DNS dependency: counters=%+v err=%v",
					counters, err,
				)
			}
		})
	}
}

func TestAcceptanceAuditBoundaryUDPFlowInvalidContract(t *testing.T) {
	for _, name := range []string{
		"context",
		"dial",
		"exchange",
		"wait",
		"source",
		"target",
	} {
		t.Run(name, func(t *testing.T) {
			f := newUDPFlowTestFixture(t)

			ctx := t.Context()
			source := f.socket.source
			target := f.socket.target

			var dial udpProbeDial = f.dial
			var exchange udpDNSFlowExchange = f.exchange
			var wait udpFlowWait = f.wait

			switch name {
			case "context":
				var missing context.Context

				ctx = missing

			case "dial":
				dial = nil

			case "exchange":
				exchange = nil

			case "wait":
				wait = nil

			case "source":
				source = netip.Addr{}

			case "target":
				target = netip.AddrPort{}
			}

			counters, err := probeUDPFlowWith(
				ctx,
				source,
				target,
				3,
				true,
				dial,
				exchange,
				wait,
			)

			if !errors.Is(err, errInvalidProbeSocket) ||
				counters != (receipt.Counters{}) ||
				len(f.calls) != 0 ||
				f.socket.dials != 0 ||
				f.socket.conn.closed != 0 {
				t.Fatalf(
					"invalid UDP flow: counters=%+v calls=%v err=%v",
					counters, f.calls, err,
				)
			}
		})
	}
}
