package networkprobe

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"testing"
	"time"
)

// tcpCapacityElapsedTestConn independently models a read that
// reaches its assigned observation deadline.
type tcpCapacityElapsedTestConn struct {
	tcpCapacityObservationTestConn

	deadline time.Time
}

func (c *tcpCapacityElapsedTestConn) SetReadDeadline(deadline time.Time) error {
	c.deadline = deadline
	return nil
}

func (c *tcpCapacityElapsedTestConn) Read([]byte) (int, error) {
	c.reads++

	if delay := time.Until(c.deadline); delay > 0 {
		time.Sleep(delay)
	}

	return 0, os.ErrDeadlineExceeded
}

func TestTCPObservationProbeSuccessfulWindowResetFailure(t *testing.T) {
	conn := &tcpCapacityElapsedTestConn{}

	conn.resetErr = errTCPCapacityTestFailure

	err := observeTCPQuietFor(
		t.Context(), conn, 5*time.Millisecond,
	)

	if !errors.Is(err, errTCPCapacityTestFailure) ||
		conn.resets != 1 ||
		conn.closed != 0 {
		t.Fatalf("successful observation with failed reset: %v", err)
	}
}

func TestTCPObservationProbeNativeContractValidation(t *testing.T) {
	err := observeTCPQuiet(t.Context(), nil)

	if !errors.Is(err, errInvalidProbeSocket) {
		t.Fatalf("missing native observation socket: %v", err)
	}
}

func newTCPObservationTestPair(t *testing.T) (net.Conn, *net.TCPConn) {
	t.Helper()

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

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	client, err := (&net.Dialer{}).DialContext(
		ctx, "tcp4", listener.Addr().String(),
	)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, client)

	server, err := listener.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, server)

	if err := server.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}

	return client, server
}

func TestTCPObservationProbeNativeQuietAndReuse(t *testing.T) {
	client, server := newTCPObservationTestPair(t)

	const window = 20 * time.Millisecond

	start := time.Now()

	if err := observeTCPQuietFor(t.Context(), client, window); err != nil {
		t.Fatal(err)
	}

	if time.Since(start) < window {
		t.Fatal("native observation ended prematurely")
	}

	if _, err := server.Write([]byte{0x42}); err != nil {
		t.Fatal(err)
	}

	// Do not install a new client deadline: the preceding
	// observation must already have cleared its deadline.
	var received [1]byte

	if _, err := io.ReadFull(client, received[:]); err != nil {
		t.Fatalf("connection not reusable after observation: %v", err)
	}

	if received[0] != 0x42 {
		t.Fatal("unexpected data after observation")
	}
}

func TestTCPObservationProbeNativeUnexpectedData(t *testing.T) {
	client, server := newTCPObservationTestPair(t)

	if _, err := server.Write([]byte{0x42}); err != nil {
		t.Fatal(err)
	}

	err := observeTCPQuietFor(
		t.Context(), client, 100*time.Millisecond,
	)

	if !errors.Is(err, errTCPCapacityObservationFailed) {
		t.Fatalf("unexpected native response data: %v", err)
	}
}

func TestTCPObservationProbeNativeEOF(t *testing.T) {
	client, server := newTCPObservationTestPair(t)

	if err := server.CloseWrite(); err != nil {
		t.Fatal(err)
	}

	err := observeTCPQuietFor(
		t.Context(), client, 20*time.Millisecond,
	)

	if !errors.Is(err, errTCPCapacityObservationFailed) ||
		!errors.Is(err, io.EOF) {
		t.Fatalf("premature native connection closure: %v", err)
	}
}
