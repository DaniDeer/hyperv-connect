package networkprobe

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestTCPDNSProbeFrameBoundaries(t *testing.T) {
	for _, size := range []int{0, 11, 65536} {
		conn := &tcpDNSProbeTestConn{}

		err := writeTCPDNSFrame(conn, make([]byte, size))

		if !errors.Is(err, errInvalidDNSProbe) || conn.writes != 0 {
			t.Fatalf("invalid frame size %d: %v", size, err)
		}
	}

	message := bytes.Repeat([]byte{0x42}, 65535)

	conn := &tcpDNSProbeTestConn{}

	if err := writeTCPDNSFrame(conn, message); err != nil {
		t.Fatal(err)
	}

	frame := conn.request.Bytes()

	if len(frame) != 65537 ||
		frame[0] != 0xff ||
		frame[1] != 0xff {
		t.Fatal("invalid maximum-sized frame")
	}

	conn.response = bytes.NewReader(frame)

	received, err := readTCPDNSFrame(conn)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(received, message) {
		t.Fatal("maximum-sized frame was corrupted")
	}
}

func TestTCPDNSProbeFrameIsolation(t *testing.T) {
	first := tcpDNSProbeTestResponse()
	second := tcpDNSProbeTestResponse()

	second[3] = 0x35

	wire := bytes.Join([][]byte{first, second}, nil)

	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(wire),
	}

	firstMessage, err := readTCPDNSFrame(conn)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(firstMessage, first[2:]) ||
		conn.response.Len() != len(second) {
		t.Fatal("first frame consumed subsequent data")
	}

	secondMessage, err := readTCPDNSFrame(conn)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(secondMessage, second[2:]) ||
		conn.response.Len() != 0 {
		t.Fatal("second frame not consumed correctly")
	}
}

func TestTCPDNSProbeZeroTransaction(t *testing.T) {
	response := tcpDNSProbeTestResponse()

	response[2] = 0
	response[3] = 0

	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(response),
	}

	err := exchangeTCPDNSWith(
		t.Context(),
		conn,
		tcpDNSProbeTestName,
		0,
		netip.MustParseAddr("192.0.2.1"),
		bytes.NewReader([]byte{0, 0}),
	)
	if err != nil {
		t.Fatal(err)
	}

	expected := tcpDNSProbeTestRequest()
	expected[2] = 0
	expected[3] = 0

	if !bytes.Equal(conn.request.Bytes(), expected) {
		t.Fatal("zero transaction identity changed")
	}
}

func TestTCPDNSProbeCancellationDuringIO(t *testing.T) {
	client, server := net.Pipe()

	closeProbeTestResource(t, client)
	closeProbeTestResource(t, server)

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()

	err := exchangeTCPDNS(
		ctx,
		client,
		tcpDNSProbeTestName,
		0,
		netip.MustParseAddr("192.0.2.1"),
	)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocked TCP DNS exchange: %v", err)
	}
}

// serveTCPDNSProbeTest independently reads the request frame
// and replies using the fixed wire-format regression fixture.
func serveTCPDNSProbeTest(
	listener *net.TCPListener,
) (resultErr error) {
	conn, err := listener.AcceptTCP()
	if err != nil {
		return err
	}

	defer func() {
		resultErr = errors.Join(resultErr, conn.Close())
	}()

	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}

	expected := tcpDNSProbeTestRequest()
	request := make([]byte, len(expected))

	if _, err := io.ReadFull(conn, request); err != nil {
		return err
	}

	copy(expected[2:4], request[2:4])

	if !bytes.Equal(request, expected) {
		return errors.New("unexpected native TCP DNS request")
	}

	response := tcpDNSProbeTestResponse()

	copy(response[2:4], request[2:4])

	if _, err := io.Copy(
		conn, bytes.NewReader(response[:2]),
	); err != nil {
		return err
	}

	_, err = io.Copy(
		conn, bytes.NewReader(response[2:]),
	)

	return err
}

func TestTCPDNSProbeNativeExchange(t *testing.T) {
	listener, err := net.ListenTCP(
		"tcp4",
		&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)},
	)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, listener)

	if err := listener.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)

	go func() {
		done <- serveTCPDNSProbeTest(listener)
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	target := listener.Addr().String()

	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp4", target)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, conn)

	err = exchangeTCPDNS(
		ctx,
		conn,
		tcpDNSProbeTestName,
		0,
		netip.MustParseAddr("192.0.2.1"),
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
