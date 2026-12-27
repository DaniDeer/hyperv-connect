package networkprobe

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestTCPDNSPendingProbeZeroTransaction(t *testing.T) {
	response := tcpDNSProbeTestResponse()

	response[2] = 0
	response[3] = 0

	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(response),
	}

	expected, err := sendTCPDNSRequestWith(
		t.Context(),
		conn,
		tcpDNSProbeTestName,
		0,
		netip.MustParseAddr("192.0.2.1"),
		bytes.NewReader([]byte{0, 0}),
	)

	if err != nil || expected.transactionID != 0 {
		t.Fatalf("zero transaction identity: %+v, error = %v", expected, err)
	}

	if err := receiveTCPDNSResponse(t.Context(), conn, expected); err != nil {
		t.Fatal(err)
	}
}

func TestTCPDNSPendingProbeIndependentTransactions(t *testing.T) {
	first := &tcpDNSProbeTestConn{
		response: bytes.NewReader(tcpDNSProbeTestResponse()),
	}

	response := tcpDNSProbeTestResponse()
	response[3] = 0x35

	second := &tcpDNSProbeTestConn{
		response: bytes.NewReader(response),
	}

	firstExpected, err := sendPendingTCPDNSProbeTest(
		t.Context(), first,
	)
	if err != nil {
		t.Fatal(err)
	}

	secondExpected, err := sendTCPDNSRequestWith(
		t.Context(),
		second,
		tcpDNSProbeTestName,
		0,
		netip.MustParseAddr("192.0.2.1"),
		bytes.NewReader([]byte{0x12, 0x35}),
	)
	if err != nil {
		t.Fatal(err)
	}

	if firstExpected.transactionID == secondExpected.transactionID {
		t.Fatal("independent transactions unexpectedly share identity")
	}

	if err := receiveTCPDNSResponse(
		t.Context(), second, secondExpected,
	); err != nil {
		t.Fatal(err)
	}

	if err := receiveTCPDNSResponse(
		t.Context(), first, firstExpected,
	); err != nil {
		t.Fatal(err)
	}
}

type pendingTCPDNSCancellingEntropy struct {
	cancel context.CancelFunc
}

func (e pendingTCPDNSCancellingEntropy) Read(p []byte) (int, error) {
	n := copy(p, []byte{0x12, 0x34})
	e.cancel()

	return n, nil
}

func TestTCPDNSPendingProbeCancellationAfterEntropy(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(tcpDNSProbeTestResponse()),
	}

	expected, err := sendTCPDNSRequestWith(
		ctx,
		conn,
		tcpDNSProbeTestName,
		0,
		netip.MustParseAddr("192.0.2.1"),
		pendingTCPDNSCancellingEntropy{cancel: cancel},
	)

	if !errors.Is(err, context.Canceled) ||
		expected != (dnsExpectation{}) ||
		conn.writes != 0 {
		t.Fatalf("cancelled request preparation: %+v, error = %v",
			expected, err)
	}
}

func TestTCPDNSPendingProbeBlockedReceive(t *testing.T) {
	client, server := net.Pipe()

	closeProbeTestResource(t, client)
	closeProbeTestResource(t, server)

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()

	err := receiveTCPDNSResponse(
		ctx, client, pendingTCPDNSProbeExpectation(),
	)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocked pending response: %v", err)
	}
}

func TestTCPDNSPendingProbeNativeSplit(t *testing.T) {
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

	conn, err := (&net.Dialer{}).DialContext(
		ctx, "tcp4", listener.Addr().String(),
	)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, conn)

	expected, err := sendTCPDNSRequest(
		ctx,
		conn,
		tcpDNSProbeTestName,
		0,
		netip.MustParseAddr("192.0.2.1"),
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := receiveTCPDNSResponse(ctx, conn, expected); err != nil {
		t.Fatal(err)
	}

	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
