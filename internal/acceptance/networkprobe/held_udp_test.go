package networkprobe

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

const heldUDPTestWindow = 20 * time.Millisecond

var errHeldUDPTestFailure = errors.New(
	"held UDP test operation failed",
)

type heldUDPTestConn struct {
	net.Conn

	request  []byte
	response []byte

	writes int
	reads  int

	writeErr   error
	readErr    error
	shortWrite bool

	waitForTimeout bool

	setupErr error
	resetErr error

	failSetupAt int
	failResetAt int

	cancel context.CancelFunc

	mu         sync.Mutex
	deadline   time.Time
	setupCalls int
	resetCalls int
}

func (c *heldUDPTestConn) Write(p []byte) (int, error) {
	c.writes++
	c.request = bytes.Clone(p)

	if c.shortWrite {
		return len(p) - 1, c.writeErr
	}

	if c.writeErr != nil {
		return 0, c.writeErr
	}

	return len(p), nil
}

func (c *heldUDPTestConn) Read(p []byte) (int, error) {
	c.reads++

	if c.waitForTimeout {
		c.mu.Lock()
		deadline := c.deadline
		c.mu.Unlock()

		if deadline.IsZero() {
			return 0, errHeldUDPTestFailure
		}

		if remaining := time.Until(deadline); remaining > 0 {
			time.Sleep(remaining)
		}

		return 0, os.ErrDeadlineExceeded
	}

	if c.cancel != nil {
		c.cancel()
	}

	return copy(p, c.response), c.readErr
}

func (c *heldUDPTestConn) SetDeadline(
	deadline time.Time,
) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.deadline = deadline

	if deadline.IsZero() {
		c.resetCalls++

		if c.failResetAt == c.resetCalls {
			return c.resetErr
		}

		return nil
	}

	c.setupCalls++

	if c.failSetupAt == c.setupCalls {
		return c.setupErr
	}

	return nil
}

func heldUDPTestDNSQuery() []byte {
	return []byte{
		0x12, 0x34,
		0x01, 0x00,
		0x00, 0x01,
		0x00, 0x00,
		0x00, 0x00,
		0x00, 0x00,

		0x07, 'e', 'x', 'a', 'm', 'p', 'l', 'e',
		0x07, 'i', 'n', 'v', 'a', 'l', 'i', 'd',
		0x00,

		0x00, 0x01,
		0x00, 0x01,
	}
}

func heldUDPTestDNSResponse() []byte {
	response := heldUDPTestDNSQuery()

	response[2] = 0x81
	response[3] = 0x83

	return response
}

func runHeldUDPTestObservation(
	ctx context.Context,
	conn net.Conn,
) (receipt.Counters, bool, error) {
	return observeHeldUDPDNSWith(
		ctx,
		conn,
		3,
		bytes.NewReader([]byte{0x12, 0x34}),
		heldUDPTestWindow,
	)
}

func requireHeldUDPTestFailure(
	t *testing.T,
	counters receipt.Counters,
	unavailable bool,
	err error,
	expected error,
) {
	t.Helper()

	if counters != (receipt.Counters{}) ||
		unavailable ||
		err == nil ||
		(expected != nil && !errors.Is(err, expected)) {
		t.Fatalf(
			"expected inconclusive failure: counters=%+v unavailable=%v err=%v",
			counters, unavailable, err,
		)
	}
}

func TestHeldUDPProbeTimingContract(t *testing.T) {
	if heldUDPObservationWindow != 5*time.Second {
		t.Fatal("unexpected held UDP observation window")
	}
}

func TestHeldUDPProbeValidExchange(t *testing.T) {
	conn := &heldUDPTestConn{
		response: heldUDPTestDNSResponse(),
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		t.Context(), conn,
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
		conn.reads != 1 ||
		!bytes.Equal(conn.request, heldUDPTestDNSQuery()) {
		t.Fatalf(
			"valid exchange: counters=%+v unavailable=%v err=%v",
			counters, unavailable, err,
		)
	}
}

func TestHeldUDPProbeWriteRefusal(t *testing.T) {
	conn := &heldUDPTestConn{
		writeErr: syscall.ECONNREFUSED,
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		t.Context(), conn,
	)

	if err != nil ||
		!unavailable ||
		counters != (receipt.Counters{}) ||
		conn.writes != 1 ||
		conn.reads != 0 {
		t.Fatalf(
			"write refusal: counters=%+v unavailable=%v err=%v",
			counters, unavailable, err,
		)
	}
}

func TestHeldUDPProbeReadRefusal(t *testing.T) {
	conn := &heldUDPTestConn{
		readErr: &net.OpError{
			Op:  "read",
			Net: "udp",
			Err: syscall.ECONNREFUSED,
		},
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		t.Context(), conn,
	)

	if err != nil ||
		!unavailable ||
		counters != (receipt.Counters{}) ||
		conn.writes != 1 ||
		conn.reads != 1 {
		t.Fatalf(
			"read refusal: counters=%+v unavailable=%v err=%v",
			counters, unavailable, err,
		)
	}
}

func TestHeldUDPProbeCompleteReceiveTimeout(t *testing.T) {
	conn := &heldUDPTestConn{
		waitForTimeout: true,
	}

	started := time.Now()

	counters, unavailable, err := runHeldUDPTestObservation(
		t.Context(), conn,
	)

	if err != nil ||
		!unavailable ||
		counters != (receipt.Counters{}) ||
		conn.writes != 1 ||
		conn.reads != 1 {
		t.Fatalf(
			"receive timeout: counters=%+v unavailable=%v err=%v",
			counters, unavailable, err,
		)
	}

	if time.Since(started) < heldUDPTestWindow {
		t.Fatal("receive timeout observed prematurely")
	}
}

func TestHeldUDPProbeEarlyTimeout(t *testing.T) {
	conn := &heldUDPTestConn{
		readErr: os.ErrDeadlineExceeded,
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		t.Context(), conn,
	)

	requireHeldUDPTestFailure(
		t, counters, unavailable, err,
		os.ErrDeadlineExceeded,
	)
}

func TestHeldUDPProbeWriteTimeout(t *testing.T) {
	conn := &heldUDPTestConn{
		writeErr: os.ErrDeadlineExceeded,
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		t.Context(), conn,
	)

	requireHeldUDPTestFailure(
		t, counters, unavailable, err,
		os.ErrDeadlineExceeded,
	)
}

func TestHeldUDPProbeInvalidResponse(t *testing.T) {
	wrongTransaction := heldUDPTestDNSResponse()
	wrongTransaction[1] = 0x35

	wrongCode := heldUDPTestDNSResponse()
	wrongCode[3] = 0x82

	for _, response := range [][]byte{
		nil,
		{0x12, 0x34},
		wrongTransaction,
		wrongCode,
		make([]byte, udpProbeMaxDatagramSize+1),
	} {
		conn := &heldUDPTestConn{
			response: response,
		}

		counters, unavailable, err := runHeldUDPTestObservation(
			t.Context(), conn,
		)

		requireHeldUDPTestFailure(
			t, counters, unavailable, err, nil,
		)

		if conn.writes != 1 || conn.reads != 1 {
			t.Fatal("invalid response was not observed")
		}
	}
}

func TestHeldUDPProbeUnrelatedFailure(t *testing.T) {
	for _, failure := range []error{
		errHeldUDPTestFailure,
		syscall.EHOSTUNREACH,
		net.ErrClosed,
		io.EOF,
	} {
		conn := &heldUDPTestConn{
			readErr: failure,
		}

		counters, unavailable, err := runHeldUDPTestObservation(
			t.Context(), conn,
		)

		requireHeldUDPTestFailure(
			t, counters, unavailable, err, failure,
		)
	}
}

func TestHeldUDPProbeMixedRefusal(t *testing.T) {
	failure := fmt.Errorf(
		"read: %w",
		errors.Join(
			syscall.ECONNREFUSED,
			errHeldUDPTestFailure,
		),
	)

	conn := &heldUDPTestConn{
		readErr: failure,
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		t.Context(), conn,
	)

	requireHeldUDPTestFailure(
		t, counters, unavailable, err, failure,
	)
}

func TestHeldUDPProbeResponseWithRefusal(t *testing.T) {
	conn := &heldUDPTestConn{
		response: heldUDPTestDNSResponse(),
		readErr:  syscall.ECONNREFUSED,
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		t.Context(), conn,
	)

	requireHeldUDPTestFailure(
		t, counters, unavailable, err,
		syscall.ECONNREFUSED,
	)
}

func TestHeldUDPProbePartialWrite(t *testing.T) {
	for _, failure := range []error{
		nil,
		syscall.ECONNREFUSED,
	} {
		conn := &heldUDPTestConn{
			shortWrite: true,
			writeErr:   failure,
		}

		counters, unavailable, err := runHeldUDPTestObservation(
			t.Context(), conn,
		)

		requireHeldUDPTestFailure(
			t, counters, unavailable, err, io.ErrShortWrite,
		)

		if conn.reads != 0 {
			t.Fatal("read after incomplete datagram write")
		}
	}
}

func TestHeldUDPProbeDeadlineSetupRefusal(t *testing.T) {
	conn := &heldUDPTestConn{
		setupErr:    syscall.ECONNREFUSED,
		failSetupAt: 1,
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		t.Context(), conn,
	)

	requireHeldUDPTestFailure(
		t, counters, unavailable, err,
		syscall.ECONNREFUSED,
	)

	if conn.writes != 0 || conn.reads != 0 {
		t.Fatal("exchange after failed deadline setup")
	}
}

func TestHeldUDPProbeReadDeadlineSetupRefusal(t *testing.T) {
	conn := &heldUDPTestConn{
		setupErr:    syscall.ECONNREFUSED,
		failSetupAt: 2,
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		t.Context(), conn,
	)

	requireHeldUDPTestFailure(
		t, counters, unavailable, err,
		syscall.ECONNREFUSED,
	)

	if conn.writes != 1 || conn.reads != 0 {
		t.Fatal("read after failed receive deadline setup")
	}
}

func TestHeldUDPProbeRefusalResetFailure(t *testing.T) {
	conn := &heldUDPTestConn{
		readErr:     syscall.ECONNREFUSED,
		resetErr:    errHeldUDPTestFailure,
		failResetAt: 2,
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		t.Context(), conn,
	)

	requireHeldUDPTestFailure(
		t, counters, unavailable, err,
		errHeldUDPTestFailure,
	)
}

func TestHeldUDPProbeTimeoutResetFailure(t *testing.T) {
	conn := &heldUDPTestConn{
		waitForTimeout: true,
		resetErr:       context.DeadlineExceeded,
		failResetAt:    2,
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		t.Context(), conn,
	)

	requireHeldUDPTestFailure(
		t, counters, unavailable, err,
		context.DeadlineExceeded,
	)
}

func TestHeldUDPProbeSuccessResetFailure(t *testing.T) {
	conn := &heldUDPTestConn{
		response:    heldUDPTestDNSResponse(),
		resetErr:    errHeldUDPTestFailure,
		failResetAt: 2,
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		t.Context(), conn,
	)

	requireHeldUDPTestFailure(
		t, counters, unavailable, err,
		errHeldUDPTestFailure,
	)
}

func TestHeldUDPProbeCancelledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	conn := &heldUDPTestConn{}

	counters, unavailable, err := runHeldUDPTestObservation(
		ctx, conn,
	)

	requireHeldUDPTestFailure(
		t, counters, unavailable, err,
		context.Canceled,
	)

	if conn.writes != 0 || conn.reads != 0 {
		t.Fatal("exchange started after cancellation")
	}
}

func TestHeldUDPProbeCancellationDuringRead(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	conn := &heldUDPTestConn{
		readErr: syscall.ECONNREFUSED,
		cancel:  cancel,
	}

	counters, unavailable, err := runHeldUDPTestObservation(
		ctx, conn,
	)

	requireHeldUDPTestFailure(
		t, counters, unavailable, err,
		context.Canceled,
	)
}

func TestHeldUDPProbeParentDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		heldUDPTestWindow,
	)
	defer cancel()

	conn := &heldUDPTestConn{
		waitForTimeout: true,
	}

	counters, unavailable, err := observeHeldUDPDNSWith(
		ctx,
		conn,
		3,
		bytes.NewReader([]byte{0x12, 0x34}),
		heldUDPObservationWindow,
	)

	requireHeldUDPTestFailure(
		t, counters, unavailable, err,
		context.DeadlineExceeded,
	)
}

func TestHeldUDPProbeEntropyFailure(t *testing.T) {
	conn := &heldUDPTestConn{}

	counters, unavailable, err := observeHeldUDPDNSWith(
		t.Context(),
		conn,
		3,
		bytes.NewReader(nil),
		heldUDPTestWindow,
	)

	requireHeldUDPTestFailure(
		t, counters, unavailable, err, io.EOF,
	)

	if conn.writes != 0 || conn.reads != 0 {
		t.Fatal("exchange started without transaction entropy")
	}
}

func TestHeldUDPProbeInvalidDNSCode(t *testing.T) {
	conn := &heldUDPTestConn{}

	for _, rcode := range []uint8{16, 255} {
		counters, unavailable, err := observeHeldUDPDNSWith(
			t.Context(),
			conn,
			rcode,
			bytes.NewReader([]byte{0x12, 0x34}),
			heldUDPTestWindow,
		)

		requireHeldUDPTestFailure(
			t, counters, unavailable, err, nil,
		)
	}

	if conn.writes != 0 || conn.reads != 0 {
		t.Fatal("exchange started with invalid DNS expectation")
	}
}

func TestHeldUDPProbeInvalidDependencies(t *testing.T) {
	conn := &heldUDPTestConn{}

	cases := []struct {
		ctx     context.Context
		conn    net.Conn
		entropy io.Reader
		window  time.Duration
	}{
		{
			nil, conn, bytes.NewReader(nil),
			heldUDPTestWindow,
		},
		{
			t.Context(), nil, bytes.NewReader(nil),
			heldUDPTestWindow,
		},
		{
			t.Context(), conn, nil,
			heldUDPTestWindow,
		},
		{
			t.Context(), conn, bytes.NewReader(nil),
			0,
		},
		{
			t.Context(), conn, bytes.NewReader(nil),
			-time.Second,
		},
		{
			t.Context(), conn, bytes.NewReader(nil),
			heldUDPObservationWindow + time.Second,
		},
	}

	for _, tc := range cases {
		counters, unavailable, err := observeHeldUDPDNSWith(
			tc.ctx, tc.conn, 3,
			tc.entropy, tc.window,
		)

		requireHeldUDPTestFailure(
			t, counters, unavailable, err, nil,
		)
	}

	if conn.writes != 0 ||
		conn.reads != 0 ||
		conn.setupCalls != 0 {
		t.Fatal("invalid contract operated on connection")
	}
}
