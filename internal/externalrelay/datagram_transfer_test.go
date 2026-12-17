package externalrelay

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/observability"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/relay"
)

type loopbackDatagramEndpoint struct {
	conn      *net.UDPConn
	ctx       context.Context
	cancel    context.CancelFunc
	peer      netip.AddrPort
	buffer    [65535]byte
	closeOnce sync.Once
	closeErr  error
}

var _ relay.DatagramConnection = (*loopbackDatagramEndpoint)(nil)

func newLoopbackDatagramEndpoint(
	conn *net.UDPConn,
	peer netip.AddrPort,
) *loopbackDatagramEndpoint {
	ctx, cancel := context.WithCancel(context.Background())

	return &loopbackDatagramEndpoint{
		conn:   conn,
		ctx:    ctx,
		cancel: cancel,
		peer:   peer,
	}
}

func (e *loopbackDatagramEndpoint) Read() ([]byte, error) {
	n, peer, err := e.conn.ReadFromUDPAddrPort(e.buffer[:])
	if err != nil {
		return nil, err
	}

	if peer != e.peer {
		return nil, errors.New("unexpected test datagram peer")
	}

	return e.buffer[:n], nil
}

func (e *loopbackDatagramEndpoint) Write(payload []byte) error {
	n, err := e.conn.WriteToUDPAddrPort(payload, e.peer)
	if err != nil {
		return err
	}

	if n != len(payload) {
		return errors.New("partial test datagram write")
	}

	return nil
}

func (e *loopbackDatagramEndpoint) Close() error {
	e.closeOnce.Do(func() {
		e.cancel()
		e.closeErr = e.conn.Close()
	})

	return e.closeErr
}

func (e *loopbackDatagramEndpoint) Context() context.Context {
	return e.ctx
}

func (e *loopbackDatagramEndpoint) LocalAddr() netip.AddrPort {
	return e.conn.LocalAddr().(*net.UDPAddr).AddrPort()
}

func (e *loopbackDatagramEndpoint) RemoteAddr() netip.AddrPort {
	return e.peer
}

func listenTestUDP(
	t *testing.T,
	deadline time.Time,
) *net.UDPConn {
	t.Helper()

	conn, err := net.ListenUDP(
		"udp4",
		&net.UDPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = conn.Close()
	})

	if err := conn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	return conn
}

func testUDPAddr(conn *net.UDPConn) netip.AddrPort {
	return conn.LocalAddr().(*net.UDPAddr).AddrPort()
}

func exchangeTestDatagram(
	t *testing.T,
	sender *net.UDPConn,
	destination netip.AddrPort,
	receiver *net.UDPConn,
	expectedPeer netip.AddrPort,
	payload []byte,
) {
	t.Helper()

	n, err := sender.WriteToUDPAddrPort(payload, destination)
	if err != nil {
		t.Fatal(err)
	}

	if n != len(payload) {
		t.Fatal("incorrect datagram write size")
	}

	buffer := make([]byte, 65535)

	n, peer, err := receiver.ReadFromUDPAddrPort(buffer)
	if err != nil {
		t.Fatal(err)
	}

	if peer != expectedPeer {
		t.Fatalf("unexpected datagram source: %s", peer)
	}

	if !bytes.Equal(buffer[:n], payload) {
		t.Fatal("datagram payload mismatch")
	}
}

func TestObservedExternalDatagramRelayTransfer(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	deadline, _ := ctx.Deadline()

	local := observability.NewLocal(nil)

	t.Cleanup(func() {
		shutdownCtx, shutdownCancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer shutdownCancel()

		if err := local.Shutdown(shutdownCtx); err != nil {
			t.Error(err)
		}
	})

	observer, err := observability.NewFlowObserver(
		local.Telemetry(),
	)
	if err != nil {
		t.Fatal(err)
	}

	const authorized = "192.0.2.10:53"

	destination := netip.MustParseAddrPort(authorized)

	p, err := policy.NewWithUDP("", authorized)
	if err != nil {
		t.Fatal(err)
	}

	client := listenTestUDP(t, deadline)
	guestSocket := listenTestUDP(t, deadline)
	nativeSocket := listenTestUDP(t, deadline)
	service := listenTestUDP(t, deadline)

	guest := newLoopbackDatagramEndpoint(
		guestSocket,
		testUDPAddr(client),
	)
	defer testutil.CloseResource(t, guest)

	native := newLoopbackDatagramEndpoint(
		nativeSocket,
		testUDPAddr(service),
	)
	defer testutil.CloseResource(t, native)

	guestAddr := guest.LocalAddr()
	nativeAddr := native.LocalAddr()

	tr := &datagramAuthorizationTransport{
		connect: func(
			_ context.Context,
			requested netip.AddrPort,
		) (relay.DatagramConnection, error) {
			if requested != destination {
				return nil, errors.New("unexpected destination")
			}

			return native, nil
		},
	}

	observer.Requested(ctx, observability.ProtocolUDP)

	flowCtx, flow := observer.StartFlow(
		ctx,
		observability.ProtocolUDP,
	)

	type completion struct {
		result  relay.DatagramResult
		err     error
		outcome observability.Outcome
	}

	done := make(chan completion, 1)
	workerDone := make(chan struct{})

	defer func() {
		cancel()

		// Ensure the worker finishes before telemetry shutdown,
		// including when an assertion fails.
		_ = guest.Close()
		_ = native.Close()

		select {
		case <-workerDone:
		case <-time.After(5 * time.Second):
			t.Error("datagram relay worker did not terminate")
		}
	}()

	go func() {
		defer close(workerDone)

		result, err := ServeObservedDatagramRelay(
			flowCtx,
			guest,
			destination,
			p,
			tr,
			10*time.Second,
			flow,
		)

		outcome := ClassifyOutcome(flowCtx, err)

		flow.Finish(
			outcome,
			observability.Transfer{
				SentBytes:         testutil.CheckedInt64(t, result.LeftToRight.Bytes),
				ReceivedBytes:     testutil.CheckedInt64(t, result.RightToLeft.Bytes),
				SentDatagrams:     testutil.CheckedInt64(t, result.LeftToRight.Datagrams),
				ReceivedDatagrams: testutil.CheckedInt64(t, result.RightToLeft.Datagrams),
			},
		)

		done <- completion{
			result:  result,
			err:     err,
			outcome: outcome,
		}
	}()

	request := []byte("external datagram request")
	response := []byte("external datagram response")

	exchangeTestDatagram(
		t,
		client,
		guestAddr,
		service,
		nativeAddr,
		request,
	)

	exchangeTestDatagram(
		t,
		service,
		nativeAddr,
		client,
		guestAddr,
		response,
	)

	// A zero-length UDP datagram is a valid datagram.
	exchangeTestDatagram(
		t,
		client,
		guestAddr,
		service,
		nativeAddr,
		[]byte{},
	)

	exchangeTestDatagram(
		t,
		service,
		nativeAddr,
		client,
		guestAddr,
		[]byte{},
	)

	// End the datagram session without waiting for idle expiry.
	cancel()

	select {
	case completed := <-done:
		if !errors.Is(completed.err, context.Canceled) {
			t.Fatalf("unexpected relay termination: %v",
				completed.err)
		}

		if completed.outcome != observability.OutcomeCancelled {
			t.Fatalf("unexpected flow outcome: %s",
				completed.outcome.String())
		}

		if completed.result.LeftToRight.Datagrams != 2 ||
			completed.result.RightToLeft.Datagrams != 2 {
			t.Fatalf("incorrect datagram accounting: %+v",
				completed.result)
		}

		if completed.result.LeftToRight.Bytes != uint64(len(request)) ||
			completed.result.RightToLeft.Bytes != uint64(len(response)) {
			t.Fatalf("incorrect byte accounting: %+v",
				completed.result)
		}

	case <-time.After(5 * time.Second):
		t.Fatal("datagram relay did not terminate")
	}

	if guest.Context().Err() == nil {
		t.Fatal("guest endpoint was not closed")
	}

	if native.Context().Err() == nil {
		t.Fatal("native endpoint was not closed")
	}

	if tr.udpCalls != 1 || tr.tcpCalls != 0 {
		t.Fatal("incorrect transport invocation")
	}

	assertObservedConnectionMetric(
		t,
		local,
		observability.ProtocolUDP,
		observability.OutcomeSuccess,
	)

	assertObservedTransferMetrics(
		t,
		local,
		observability.ProtocolUDP,
		observability.OutcomeCancelled,
		observability.Transfer{
			SentBytes:         int64(len(request)),
			ReceivedBytes:     int64(len(response)),
			SentDatagrams:     2,
			ReceivedDatagrams: 2,
		},
	)
}
