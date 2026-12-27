package networkprobe

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"syscall"
	"testing"
	"time"
)

type udpProbeTestConn struct {
	net.Conn
	request      []byte
	response     []byte
	writes       int
	reads        int
	closed       int
	partialWrite bool
	writeErr     error
	readErr      error
	closeErr     error
}

func (conn *udpProbeTestConn) SetDeadline(time.Time) error {
	return nil
}

func (conn *udpProbeTestConn) Write(data []byte) (int, error) {
	conn.writes++
	conn.request = bytes.Clone(data)

	if conn.writeErr != nil {
		return 0, conn.writeErr
	}

	if conn.partialWrite {
		return len(data) - 1, nil
	}

	return len(data), nil
}

func (conn *udpProbeTestConn) Read(buffer []byte) (int, error) {
	conn.reads++

	return copy(buffer, conn.response), conn.readErr
}

func (conn *udpProbeTestConn) Close() error {
	conn.closed++

	return conn.closeErr
}

type udpProbeTestFixture struct {
	t      *testing.T
	source netip.Addr
	target netip.AddrPort
	conn   *udpProbeTestConn
	dials  int
}

func newUDPProbeTestFixture(t *testing.T) *udpProbeTestFixture {
	t.Helper()

	return &udpProbeTestFixture{
		t:      t,
		source: netip.MustParseAddr("127.0.0.1"),
		target: netip.MustParseAddrPort("127.0.0.1:9000"),
		conn:   &udpProbeTestConn{},
	}
}

func (f *udpProbeTestFixture) dial(
	_ context.Context,
	network string,
	source netip.Addr,
	target netip.AddrPort,
) (net.Conn, error) {
	f.t.Helper()

	f.dials++

	if network != "udp4" || source != f.source || target != f.target {
		f.t.Fatal("incorrect UDP acquisition identity")
	}

	return f.conn, nil
}

func (f *udpProbeTestFixture) echo(
	ctx context.Context,
	entropy io.Reader,
) error {
	return probeUDPEchoWith(
		ctx, f.source, f.target, f.dial, entropy,
	)
}

func TestUDPProbeDatagramContract(t *testing.T) {
	if udpProbeMaxDatagramSize != 4096 ||
		udpEchoPayloadSize != 32 {
		t.Fatal("UDP probe contract changed")
	}
}

func TestUDPProbeDatagramValid(t *testing.T) {
	request := []byte{1, 2, 3}
	response := []byte{4, 5, 6, 7}

	conn := &udpProbeTestConn{response: response}

	actual, err := exchangeUDP(t.Context(), conn, request)

	if err != nil ||
		!bytes.Equal(actual, response) ||
		!bytes.Equal(conn.request, request) ||
		conn.writes != 1 ||
		conn.reads != 1 ||
		conn.closed != 0 {
		t.Fatalf("UDP exchange: writes=%d reads=%d err=%v",
			conn.writes, conn.reads, err)
	}

	actual[0] = 0xff

	if conn.response[0] != response[0] {
		t.Fatal("response aliases fixture storage")
	}
}

func TestUDPProbeDatagramMaximumSize(t *testing.T) {
	request := bytes.Repeat([]byte{1}, udpProbeMaxDatagramSize)
	response := bytes.Repeat([]byte{2}, udpProbeMaxDatagramSize)

	conn := &udpProbeTestConn{response: response}

	actual, err := exchangeUDP(t.Context(), conn, request)

	if err != nil || !bytes.Equal(actual, response) {
		t.Fatalf("maximum-sized exchange: %v", err)
	}
}

func TestUDPProbeDatagramInvalidRequest(t *testing.T) {
	for _, request := range [][]byte{
		nil,
		{},
		make([]byte, udpProbeMaxDatagramSize+1),
	} {
		conn := &udpProbeTestConn{}

		response, err := exchangeUDP(t.Context(), conn, request)

		if response != nil ||
			!errors.Is(err, errInvalidProbeSocket) ||
			conn.writes != 0 || conn.reads != 0 {
			t.Fatalf("invalid request of size %d: %v", len(request), err)
		}
	}
}

func TestUDPProbeDatagramInvalidResponse(t *testing.T) {
	for _, response := range [][]byte{
		nil,
		{},
		make([]byte, udpProbeMaxDatagramSize+1),
		make([]byte, udpProbeMaxDatagramSize+100),
	} {
		conn := &udpProbeTestConn{response: response}

		actual, err := exchangeUDP(
			t.Context(), conn, []byte{1},
		)

		if actual != nil ||
			!errors.Is(err, errUDPProbeFailed) ||
			conn.writes != 1 || conn.reads != 1 {
			t.Fatalf("invalid response of size %d: %v", len(response), err)
		}
	}
}

func TestUDPProbeDatagramPartialWrite(t *testing.T) {
	conn := &udpProbeTestConn{partialWrite: true}

	response, err := exchangeUDP(
		t.Context(), conn, []byte{1, 2, 3},
	)

	if response != nil ||
		!errors.Is(err, io.ErrShortWrite) ||
		conn.writes != 1 || conn.reads != 0 {
		t.Fatalf("partial datagram write: %v", err)
	}
}

func TestUDPProbeDatagramErrors(t *testing.T) {
	for _, expected := range []error{
		syscall.ECONNREFUSED,
		context.DeadlineExceeded,
		errProbeSocketTestFailure,
	} {
		conn := &udpProbeTestConn{writeErr: expected}

		response, err := exchangeUDP(
			t.Context(), conn, []byte{1},
		)

		if response != nil || !errors.Is(err, expected) ||
			conn.writes != 1 || conn.reads != 0 {
			t.Errorf("UDP write error %v became %v", expected, err)
		}

		conn = &udpProbeTestConn{readErr: expected}

		response, err = exchangeUDP(
			t.Context(), conn, []byte{1},
		)

		if response != nil || !errors.Is(err, expected) ||
			conn.writes != 1 || conn.reads != 1 {
			t.Errorf("UDP read error %v became %v", expected, err)
		}
	}
}

func TestUDPProbeDatagramCancelled(t *testing.T) {
	conn := &udpProbeTestConn{}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	response, err := exchangeUDP(ctx, conn, []byte{1})

	if response != nil ||
		!errors.Is(err, context.Canceled) ||
		conn.writes != 0 || conn.reads != 0 {
		t.Fatalf("cancelled datagram exchange: %v", err)
	}
}

func TestUDPProbeEchoValid(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	payload := bytes.Repeat([]byte{0x42}, udpEchoPayloadSize)
	f.conn.response = bytes.Clone(payload)

	err := f.echo(t.Context(), bytes.NewReader(payload))

	if err != nil ||
		f.dials != 1 ||
		f.conn.closed != 1 ||
		!bytes.Equal(f.conn.request, payload) {
		t.Fatalf("UDP echo: dials=%d closed=%d err=%v",
			f.dials, f.conn.closed, err)
	}
}

func TestUDPProbeEchoMismatch(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	payload := bytes.Repeat([]byte{0x42}, udpEchoPayloadSize)
	f.conn.response = bytes.Repeat([]byte{0x43}, udpEchoPayloadSize)

	err := f.echo(t.Context(), bytes.NewReader(payload))

	if !errors.Is(err, errUDPProbeFailed) || f.conn.closed != 1 {
		t.Fatalf("mismatched echo: %v", err)
	}
}

func TestUDPProbeEchoInsufficientEntropy(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	err := f.echo(t.Context(), bytes.NewReader([]byte{1, 2, 3}))

	if !errors.Is(err, errUDPProbeFailed) ||
		f.dials != 0 || f.conn.writes != 0 {
		t.Fatalf("insufficient entropy: %v", err)
	}
}

func TestUDPProbeEchoCloseFailure(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	payload := bytes.Repeat([]byte{0x42}, udpEchoPayloadSize)

	f.conn.response = bytes.Clone(payload)
	f.conn.closeErr = errProbeSocketTestFailure

	err := f.echo(t.Context(), bytes.NewReader(payload))

	if !errors.Is(err, errProbeSocketTestFailure) ||
		f.conn.closed != 1 {
		t.Fatalf("echo socket cleanup failure: %v", err)
	}
}

func TestUDPProbeEchoCancelled(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := f.echo(
		ctx,
		bytes.NewReader(make([]byte, udpEchoPayloadSize)),
	)

	if !errors.Is(err, context.Canceled) || f.dials != 0 {
		t.Fatalf("cancelled UDP echo: %v", err)
	}
}
