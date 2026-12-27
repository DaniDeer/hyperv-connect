package networkprobe

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/netip"
	"testing"
)

func pendingTCPDNSProbeExpectation() dnsExpectation {
	return dnsExpectation{
		transactionID: 0x1234,
		name:          tcpDNSProbeTestName,
		rcode:         0,
		address:       netip.MustParseAddr("192.0.2.1"),
	}
}

func sendPendingTCPDNSProbeTest(
	ctx context.Context,
	conn *tcpDNSProbeTestConn,
) (dnsExpectation, error) {
	return sendTCPDNSRequestWith(
		ctx,
		conn,
		tcpDNSProbeTestName,
		0,
		netip.MustParseAddr("192.0.2.1"),
		bytes.NewReader([]byte{0x12, 0x34}),
	)
}

func TestTCPDNSPendingProbeSend(t *testing.T) {
	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(tcpDNSProbeTestResponse()),
	}

	expected, err := sendPendingTCPDNSProbeTest(t.Context(), conn)

	if err != nil || expected != pendingTCPDNSProbeExpectation() {
		t.Fatalf("pending DNS expectation = %+v, error = %v", expected, err)
	}

	if !bytes.Equal(conn.request.Bytes(), tcpDNSProbeTestRequest()) ||
		conn.reads != 0 ||
		conn.closed != 0 {
		t.Fatal("send consumed response or closed socket")
	}
}

func TestTCPDNSPendingProbeReceive(t *testing.T) {
	conn := &tcpDNSProbeTestConn{
		response:  bytes.NewReader(tcpDNSProbeTestResponse()),
		readLimit: 1,
	}

	err := receiveTCPDNSResponse(
		t.Context(), conn, pendingTCPDNSProbeExpectation(),
	)
	if err != nil {
		t.Fatal(err)
	}

	if conn.writes != 0 ||
		conn.closed != 0 ||
		conn.response.Len() != 0 {
		t.Fatal("invalid pending DNS response consumption")
	}
}

func TestTCPDNSPendingProbeCompleteExchange(t *testing.T) {
	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(tcpDNSProbeTestResponse()),
	}

	expected, err := sendPendingTCPDNSProbeTest(t.Context(), conn)
	if err != nil {
		t.Fatal(err)
	}

	if err := receiveTCPDNSResponse(t.Context(), conn, expected); err != nil {
		t.Fatal(err)
	}

	if conn.closed != 0 ||
		!bytes.Equal(conn.request.Bytes(), tcpDNSProbeTestRequest()) {
		t.Fatal("invalid split DNS exchange")
	}
}

func TestTCPDNSPendingProbeTransactionMismatch(t *testing.T) {
	response := tcpDNSProbeTestResponse()
	response[3] = 0x35

	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(response),
	}

	err := receiveTCPDNSResponse(
		t.Context(), conn, pendingTCPDNSProbeExpectation(),
	)

	if !errors.Is(err, errInvalidDNSProbe) ||
		conn.reads == 0 ||
		conn.closed != 0 {
		t.Fatalf("transaction mismatch error = %v", err)
	}
}

func TestTCPDNSPendingProbeSendFailure(t *testing.T) {
	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(tcpDNSProbeTestResponse()),
		writeErr: errTCPDNSProbeTestFailure,
	}

	expected, err := sendPendingTCPDNSProbeTest(t.Context(), conn)

	if !errors.Is(err, errTCPDNSProbeTestFailure) ||
		expected != (dnsExpectation{}) ||
		conn.closed != 0 {
		t.Fatalf("failed request expectation = %+v, error = %v", expected, err)
	}
}

func TestTCPDNSPendingProbeShortWrite(t *testing.T) {
	conn := &tcpDNSProbeTestConn{
		response:   bytes.NewReader(tcpDNSProbeTestResponse()),
		shortWrite: true,
	}

	expected, err := sendPendingTCPDNSProbeTest(t.Context(), conn)

	if !errors.Is(err, io.ErrShortWrite) ||
		expected != (dnsExpectation{}) ||
		conn.reads != 0 ||
		conn.closed != 0 {
		t.Fatalf("partial request expectation = %+v, error = %v", expected, err)
	}
}

func TestTCPDNSPendingProbeReceiveFailure(t *testing.T) {
	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(nil),
		readErr:  errTCPDNSProbeTestFailure,
	}

	err := receiveTCPDNSResponse(
		t.Context(), conn, pendingTCPDNSProbeExpectation(),
	)

	if !errors.Is(err, errTCPDNSProbeTestFailure) ||
		conn.writes != 0 ||
		conn.closed != 0 {
		t.Fatalf("receive failure = %v", err)
	}
}

func TestTCPDNSPendingProbeIncompleteResponse(t *testing.T) {
	response := tcpDNSProbeTestResponse()

	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(response[:len(response)-1]),
	}

	err := receiveTCPDNSResponse(
		t.Context(), conn, pendingTCPDNSProbeExpectation(),
	)

	if err == nil || conn.reads == 0 || conn.closed != 0 {
		t.Fatalf("incomplete response error = %v", err)
	}
}

func TestTCPDNSPendingProbeCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(tcpDNSProbeTestResponse()),
	}

	expected, err := sendPendingTCPDNSProbeTest(ctx, conn)

	if !errors.Is(err, context.Canceled) ||
		expected != (dnsExpectation{}) {
		t.Fatalf("cancelled send: %+v, error = %v", expected, err)
	}

	err = receiveTCPDNSResponse(
		ctx, conn, pendingTCPDNSProbeExpectation(),
	)

	if !errors.Is(err, context.Canceled) ||
		conn.writes != 0 ||
		conn.reads != 0 ||
		conn.closed != 0 {
		t.Fatalf("cancelled receive: %v", err)
	}
}

func TestTCPDNSPendingProbeEntropyFailure(t *testing.T) {
	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(tcpDNSProbeTestResponse()),
	}

	expected, err := sendTCPDNSRequestWith(
		t.Context(),
		conn,
		tcpDNSProbeTestName,
		0,
		netip.MustParseAddr("192.0.2.1"),
		bytes.NewReader([]byte{0x12}),
	)

	if !errors.Is(err, errInvalidDNSProbe) ||
		expected != (dnsExpectation{}) ||
		conn.writes != 0 ||
		conn.closed != 0 {
		t.Fatalf("entropy failure: %+v, error = %v", expected, err)
	}
}

func TestTCPDNSPendingProbeInvalidExpectation(t *testing.T) {
	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(tcpDNSProbeTestResponse()),
	}

	err := receiveTCPDNSResponse(
		t.Context(), conn, dnsExpectation{},
	)

	if !errors.Is(err, errInvalidDNSProbe) || conn.reads != 0 {
		t.Fatalf("invalid pending expectation error = %v", err)
	}

	expected, err := sendTCPDNSRequestWith(
		t.Context(),
		conn,
		tcpDNSProbeTestName,
		16,
		netip.Addr{},
		bytes.NewReader([]byte{0x12, 0x34}),
	)

	if !errors.Is(err, errInvalidDNSProbe) ||
		expected != (dnsExpectation{}) ||
		conn.writes != 0 {
		t.Fatalf("invalid request expectation error = %v", err)
	}
}

func TestTCPDNSPendingProbeInvalidDependencies(t *testing.T) {
	expected, err := sendTCPDNSRequestWith(
		t.Context(),
		nil,
		tcpDNSProbeTestName,
		0,
		netip.Addr{},
		bytes.NewReader([]byte{0x12, 0x34}),
	)

	if !errors.Is(err, errInvalidProbeSocket) ||
		expected != (dnsExpectation{}) {
		t.Fatalf("missing send dependency error = %v", err)
	}

	err = receiveTCPDNSResponse(
		t.Context(), nil, pendingTCPDNSProbeExpectation(),
	)

	if !errors.Is(err, errInvalidProbeSocket) {
		t.Fatalf("missing receive dependency error = %v", err)
	}
}
