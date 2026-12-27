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

const tcpDNSProbeTestName = "example.test"

var errTCPDNSProbeTestFailure = errors.New("TCP DNS test failure")

type tcpDNSProbeTestConn struct {
	net.Conn

	response   *bytes.Reader
	request    bytes.Buffer
	readLimit  int
	shortWrite bool
	readErr    error
	writeErr   error
	reads      int
	writes     int
	closed     int
}

func (c *tcpDNSProbeTestConn) Read(p []byte) (int, error) {
	c.reads++

	if c.readErr != nil {
		return 0, c.readErr
	}

	if c.readLimit > 0 && len(p) > c.readLimit {
		p = p[:c.readLimit]
	}

	return c.response.Read(p)
}

func (c *tcpDNSProbeTestConn) Write(p []byte) (int, error) {
	c.writes++

	if c.writeErr != nil {
		return 0, c.writeErr
	}

	if c.shortWrite && len(p) > 1 {
		return c.request.Write(p[:1])
	}

	return c.request.Write(p)
}

func (c *tcpDNSProbeTestConn) SetDeadline(time.Time) error {
	return nil
}

func (c *tcpDNSProbeTestConn) Close() error {
	c.closed++
	return nil
}

// tcpDNSProbeTestRequest is an independently encoded recursive
// A query for example.test with transaction identity 0x1234.
func tcpDNSProbeTestRequest() []byte {
	return []byte{
		0x00, 0x1e,
		0x12, 0x34, 0x01, 0x00,
		0x00, 0x01, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00,
		0x07, 'e', 'x', 'a', 'm', 'p', 'l', 'e',
		0x04, 't', 'e', 's', 't', 0x00,
		0x00, 0x01, 0x00, 0x01,
	}
}

// tcpDNSProbeTestResponse contains one compressed A answer
// for the documentation address 192.0.2.1.
func tcpDNSProbeTestResponse() []byte {
	return []byte{
		0x00, 0x2e,
		0x12, 0x34, 0x81, 0x80,
		0x00, 0x01, 0x00, 0x01,
		0x00, 0x00, 0x00, 0x00,
		0x07, 'e', 'x', 'a', 'm', 'p', 'l', 'e',
		0x04, 't', 'e', 's', 't', 0x00,
		0x00, 0x01, 0x00, 0x01,
		0xc0, 0x0c, 0x00, 0x01,
		0x00, 0x01, 0x00, 0x00,
		0x00, 0x3c, 0x00, 0x04,
		192, 0, 2, 1,
	}
}

func runTCPDNSProbeTest(
	ctx context.Context,
	conn *tcpDNSProbeTestConn,
) error {
	return exchangeTCPDNSWith(
		ctx,
		conn,
		tcpDNSProbeTestName,
		0,
		netip.MustParseAddr("192.0.2.1"),
		bytes.NewReader([]byte{0x12, 0x34}),
	)
}

func TestTCPDNSProbeValid(t *testing.T) {
	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(tcpDNSProbeTestResponse()),
	}

	if err := runTCPDNSProbeTest(t.Context(), conn); err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(conn.request.Bytes(), tcpDNSProbeTestRequest()) {
		t.Fatalf("unexpected framed request: %x", conn.request.Bytes())
	}

	if conn.response.Len() != 0 || conn.closed != 0 {
		t.Fatal("invalid response consumption or socket ownership")
	}
}

func TestTCPDNSProbeFragmentedRead(t *testing.T) {
	conn := &tcpDNSProbeTestConn{
		response:  bytes.NewReader(tcpDNSProbeTestResponse()),
		readLimit: 1,
	}

	if err := runTCPDNSProbeTest(t.Context(), conn); err != nil {
		t.Fatal(err)
	}

	if conn.reads < 2 || conn.closed != 0 {
		t.Fatal("fragmented response not consumed correctly")
	}
}

func TestTCPDNSProbeNegativeResponse(t *testing.T) {
	response := tcpDNSProbeTestRequest()

	response[4] = 0x81
	response[5] = 0x83

	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(response),
	}

	err := exchangeTCPDNSWith(
		t.Context(),
		conn,
		tcpDNSProbeTestName,
		3,
		netip.Addr{},
		bytes.NewReader([]byte{0x12, 0x34}),
	)

	if err != nil || conn.closed != 0 {
		t.Fatalf("negative DNS exchange: %v", err)
	}
}

func TestTCPDNSProbeInvalidResponse(t *testing.T) {
	for _, tc := range []struct {
		name   string
		offset int
		value  byte
	}{
		{"transaction", 3, 0x35},
		{"response_code", 5, 0x83},
		{"truncated_flag", 4, 0x83},
		{"question", 15, 'a'},
		{"address", 47, 2},
		{"short_frame", 1, 0x01},
		{"empty_frame", 1, 0x00},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := tcpDNSProbeTestResponse()
			response[tc.offset] = tc.value

			conn := &tcpDNSProbeTestConn{
				response: bytes.NewReader(response),
			}

			err := runTCPDNSProbeTest(t.Context(), conn)

			if !errors.Is(err, errInvalidDNSProbe) {
				t.Fatalf("invalid response error = %v", err)
			}

			if conn.closed != 0 || conn.writes == 0 {
				t.Fatal("invalid exchange ownership or execution")
			}
		})
	}
}

func TestTCPDNSProbeIncompleteFrame(t *testing.T) {
	response := tcpDNSProbeTestResponse()

	for _, size := range []int{0, 1, 2, 12, len(response) - 1} {
		conn := &tcpDNSProbeTestConn{
			response: bytes.NewReader(response[:size]),
		}

		err := runTCPDNSProbeTest(t.Context(), conn)

		if err == nil || conn.reads == 0 || conn.closed != 0 {
			t.Fatalf("incomplete frame size %d: %v", size, err)
		}
	}
}

func TestTCPDNSProbeShortWrite(t *testing.T) {
	conn := &tcpDNSProbeTestConn{
		response:   bytes.NewReader(tcpDNSProbeTestResponse()),
		shortWrite: true,
	}

	err := runTCPDNSProbeTest(t.Context(), conn)

	if !errors.Is(err, io.ErrShortWrite) ||
		conn.reads != 0 ||
		conn.closed != 0 {
		t.Fatalf("short write error = %v", err)
	}
}

func TestTCPDNSProbeNetworkErrors(t *testing.T) {
	for _, readFailure := range []bool{false, true} {
		conn := &tcpDNSProbeTestConn{
			response: bytes.NewReader(tcpDNSProbeTestResponse()),
		}

		if readFailure {
			conn.readErr = errTCPDNSProbeTestFailure
		} else {
			conn.writeErr = errTCPDNSProbeTestFailure
		}

		err := runTCPDNSProbeTest(t.Context(), conn)

		if !errors.Is(err, errTCPDNSProbeTestFailure) ||
			conn.closed != 0 {
			t.Fatalf("network error = %v", err)
		}
	}
}

func TestTCPDNSProbeCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(tcpDNSProbeTestResponse()),
	}

	err := runTCPDNSProbeTest(ctx, conn)

	if !errors.Is(err, context.Canceled) ||
		conn.writes != 0 ||
		conn.reads != 0 ||
		conn.closed != 0 {
		t.Fatalf("cancelled exchange error = %v", err)
	}
}

func TestTCPDNSProbeInsufficientEntropy(t *testing.T) {
	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(tcpDNSProbeTestResponse()),
	}

	err := exchangeTCPDNSWith(
		t.Context(),
		conn,
		tcpDNSProbeTestName,
		0,
		netip.MustParseAddr("192.0.2.1"),
		bytes.NewReader([]byte{0x12}),
	)

	if !errors.Is(err, errInvalidDNSProbe) ||
		conn.writes != 0 ||
		conn.reads != 0 ||
		conn.closed != 0 {
		t.Fatalf("insufficient entropy error = %v", err)
	}
}

func TestTCPDNSProbeInvalidExpectation(t *testing.T) {
	conn := &tcpDNSProbeTestConn{
		response: bytes.NewReader(tcpDNSProbeTestResponse()),
	}

	err := exchangeTCPDNSWith(
		t.Context(),
		conn,
		tcpDNSProbeTestName,
		16,
		netip.Addr{},
		bytes.NewReader([]byte{0x12, 0x34}),
	)

	if !errors.Is(err, errInvalidDNSProbe) ||
		conn.writes != 0 ||
		conn.reads != 0 ||
		conn.closed != 0 {
		t.Fatalf("invalid expectation error = %v", err)
	}
}

func TestTCPDNSProbeInvalidDependencies(t *testing.T) {
	err := exchangeTCPDNSWith(
		t.Context(),
		nil,
		tcpDNSProbeTestName,
		0,
		netip.Addr{},
		bytes.NewReader([]byte{0x12, 0x34}),
	)

	if !errors.Is(err, errInvalidProbeSocket) {
		t.Fatalf("invalid dependency error = %v", err)
	}
}
