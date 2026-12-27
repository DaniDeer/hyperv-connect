package networkprobe

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"syscall"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestHeldUDPProbeZeroTransaction(t *testing.T) {
	response := heldUDPTestDNSResponse()

	response[0] = 0
	response[1] = 0

	conn := &heldUDPTestConn{
		response: response,
	}

	counters, unavailable, err := observeHeldUDPDNSWith(
		t.Context(),
		conn,
		3,
		bytes.NewReader([]byte{0, 0}),
		heldUDPTestWindow,
	)

	if err != nil ||
		unavailable ||
		!validSingleDNSExchange(counters) ||
		len(conn.request) < 2 ||
		conn.request[0] != 0 ||
		conn.request[1] != 0 {
		t.Fatalf(
			"zero transaction: counters=%+v unavailable=%v err=%v",
			counters, unavailable, err,
		)
	}
}

func TestHeldUDPProbeWriteRefusalResetFailure(t *testing.T) {
	conn := &heldUDPTestConn{
		writeErr:    syscall.ECONNREFUSED,
		resetErr:    errHeldUDPTestFailure,
		failResetAt: 1,
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		t.Context(), conn,
	)

	requireHeldUDPTestFailure(
		t, counters, unavailable, err,
		errHeldUDPTestFailure,
	)

	if conn.reads != 0 {
		t.Fatal("read after failed write cleanup")
	}
}

func TestHeldUDPProbeTimeoutCleanupOtherFailure(t *testing.T) {
	conn := &heldUDPTestConn{
		waitForTimeout: true,
		resetErr:       errHeldUDPTestFailure,
		failResetAt:    2,
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		t.Context(), conn,
	)

	requireHeldUDPTestFailure(
		t, counters, unavailable, err,
		errHeldUDPTestFailure,
	)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("receive timeout cause lost: %v", err)
	}
}

func TestHeldUDPProbeCancellationWithValidResponse(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	conn := &heldUDPTestConn{
		response: heldUDPTestDNSResponse(),
		cancel:   cancel,
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		ctx, conn,
	)

	requireHeldUDPTestFailure(
		t, counters, unavailable, err,
		context.Canceled,
	)
}

func TestHeldUDPProbeSingleWrappedRefusal(t *testing.T) {
	conn := &heldUDPTestConn{
		readErr: errors.Join(syscall.ECONNREFUSED),
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		t.Context(), conn,
	)

	if err != nil ||
		!unavailable ||
		counters != (receipt.Counters{}) {
		t.Fatalf(
			"single refusal: counters=%+v unavailable=%v err=%v",
			counters, unavailable, err,
		)
	}
}

func TestHeldUDPProbeNativeExchange(t *testing.T) {
	listener := newUDPProbeListener(t)

	target := netip.MustParseAddrPort(
		listener.LocalAddr().String(),
	)

	conn, err := acquireUDPSocket(
		t.Context(),
		netip.MustParseAddr("127.0.0.1"),
		target,
		dialProbe,
	)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, conn)

	result := make(chan udpNativeFlowTestResult, 1)

	go func() {
		counters, serveErr := serveUDPFlowTest(listener, 1)

		result <- udpNativeFlowTestResult{
			counters: counters,
			err:      serveErr,
		}
	}()

	ctx, cancel := context.WithTimeout(
		t.Context(),
		2*time.Second,
	)
	defer cancel()

	counters, unavailable, err := observeHeldUDPDNS(
		ctx, conn, 3,
	)

	if err != nil ||
		unavailable ||
		!validSingleDNSExchange(counters) {
		t.Fatalf(
			"native DNS exchange: counters=%+v unavailable=%v err=%v",
			counters, unavailable, err,
		)
	}

	select {
	case observed := <-result:
		if observed.err != nil ||
			observed.counters != counters {
			t.Fatalf(
				"native counter correlation: observed=%+v actual=%+v",
				observed, counters,
			)
		}

	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestHeldUDPProbeNativeReceiveTimeout(t *testing.T) {
	listener := newUDPProbeListener(t)

	target := netip.MustParseAddrPort(
		listener.LocalAddr().String(),
	)

	conn, err := acquireUDPSocket(
		t.Context(),
		netip.MustParseAddr("127.0.0.1"),
		target,
		dialProbe,
	)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, conn)

	ctx, cancel := context.WithTimeout(
		t.Context(),
		2*time.Second,
	)
	defer cancel()

	started := time.Now()

	counters, unavailable, err := observeHeldUDPDNSWith(
		ctx,
		conn,
		3,
		bytes.NewReader([]byte{0x12, 0x34}),
		heldUDPTestWindow,
	)

	if err != nil ||
		!unavailable ||
		counters != (receipt.Counters{}) {
		t.Fatalf(
			"native timeout: counters=%+v unavailable=%v err=%v",
			counters, unavailable, err,
		)
	}

	if time.Since(started) < heldUDPTestWindow {
		t.Fatal("native receive timeout observed prematurely")
	}

	// Independently establish that the DNS query reached
	// the peer even though no response was transmitted.
	var request [udpProbeMaxDatagramSize]byte

	n, _, err := listener.ReadFrom(request[:])

	if err != nil ||
		!bytes.Equal(request[:n], heldUDPTestDNSQuery()) {
		t.Fatalf("native transmitted query: n=%d err=%v",
			n, err)
	}
}

// NOERROR is a valid response code for the configured
// external DNS probe, including a correlated empty answer.
func TestHeldUDPProbeZeroResponseCode(t *testing.T) {
	response := heldUDPTestDNSResponse()
	response[3] = 0x80

	conn := &heldUDPTestConn{
		response: response,
	}

	counters, unavailable, err := observeHeldUDPDNSWith(
		t.Context(),
		conn,
		0,
		bytes.NewReader([]byte{0x12, 0x34}),
		heldUDPTestWindow,
	)

	expected := receipt.Counters{
		SentDatagrams:     1,
		ReceivedDatagrams: 1,
		SentBytes:         33,
		ReceivedBytes:     33,
	}

	if err != nil ||
		unavailable ||
		counters != expected ||
		conn.writes != 1 ||
		conn.reads != 1 {
		t.Fatalf(
			"NOERROR response: counters=%+v unavailable=%v err=%v",
			counters, unavailable, err,
		)
	}
}
