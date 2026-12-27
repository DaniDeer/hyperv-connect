package networkprobe

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

const expectedHTTPProbeRequest = "GET / HTTP/1.1\r\n" +
	"Host: gateway.hyperv-connect.test\r\n" +
	"Connection: keep-alive\r\n\r\n"

const validHTTPProbeResponse = "HTTP/1.1 200 OK\r\n" +
	"Content-Length: 28\r\n\r\n" +
	"PASS: native TCP networking\n"

var errHTTPProbeTestFailure = errors.New("HTTP test failure")

type httpProbeTestConn struct {
	net.Conn

	response   *strings.Reader
	request    bytes.Buffer
	readLimit  int
	shortWrite bool
	readErr    error
	writeErr   error
	reads      int
	writes     int
	closed     int
}

func (c *httpProbeTestConn) Read(p []byte) (int, error) {
	c.reads++

	if c.readErr != nil {
		return 0, c.readErr
	}

	if c.readLimit > 0 && len(p) > c.readLimit {
		p = p[:c.readLimit]
	}

	return c.response.Read(p)
}

func (c *httpProbeTestConn) Write(p []byte) (int, error) {
	c.writes++

	if c.writeErr != nil {
		return 0, c.writeErr
	}

	if c.shortWrite && len(p) > 1 {
		return c.request.Write(p[:1])
	}

	return c.request.Write(p)
}

func (c *httpProbeTestConn) SetDeadline(time.Time) error {
	return nil
}

func (c *httpProbeTestConn) Close() error {
	c.closed++
	return nil
}

func newHTTPProbeTestConn(response string) *httpProbeTestConn {
	return &httpProbeTestConn{
		response: strings.NewReader(response),
	}
}

func TestHTTPProbeContract(t *testing.T) {
	if httpProbeMaxResponseBytes != 16384 ||
		httpProbeResponseBody != "PASS: native TCP networking\n" {
		t.Fatal("HTTP probe contract changed")
	}
}

func TestHTTPProbeSend(t *testing.T) {
	conn := newHTTPProbeTestConn(validHTTPProbeResponse)

	if err := sendHTTPProbeRequest(t.Context(), conn); err != nil {
		t.Fatal(err)
	}

	if conn.request.String() != expectedHTTPProbeRequest ||
		conn.reads != 0 ||
		conn.closed != 0 {
		t.Fatal("invalid HTTP request or socket ownership")
	}
}

func TestHTTPProbeReceive(t *testing.T) {
	conn := newHTTPProbeTestConn(validHTTPProbeResponse)

	if err := receiveHTTPProbeResponse(t.Context(), conn); err != nil {
		t.Fatal(err)
	}

	if conn.writes != 0 ||
		conn.closed != 0 ||
		conn.response.Len() != 0 {
		t.Fatal("invalid HTTP response consumption")
	}
}

func TestHTTPProbeExchange(t *testing.T) {
	conn := newHTTPProbeTestConn(validHTTPProbeResponse)

	if err := exchangeHTTPProbe(t.Context(), conn); err != nil {
		t.Fatal(err)
	}

	if conn.request.String() != expectedHTTPProbeRequest ||
		conn.response.Len() != 0 ||
		conn.closed != 0 {
		t.Fatal("invalid HTTP exchange")
	}
}

func TestHTTPProbeFragmentedResponse(t *testing.T) {
	conn := newHTTPProbeTestConn(validHTTPProbeResponse)
	conn.readLimit = 1

	if err := receiveHTTPProbeResponse(t.Context(), conn); err != nil {
		t.Fatal(err)
	}

	if conn.reads < 2 || conn.closed != 0 {
		t.Fatal("fragmented HTTP response not consumed correctly")
	}
}

func TestHTTPProbeChunkedResponse(t *testing.T) {
	conn := newHTTPProbeTestConn(
		"HTTP/1.1 200 OK\r\n" +
			"Transfer-Encoding: chunked\r\n\r\n" +
			"1c\r\nPASS: native TCP networking\n\r\n" +
			"0\r\n\r\n",
	)

	if err := receiveHTTPProbeResponse(t.Context(), conn); err != nil {
		t.Fatal(err)
	}

	if conn.closed != 0 {
		t.Fatal("caller-owned socket closed")
	}
}

func TestHTTPProbeInvalidResponse(t *testing.T) {
	for _, tc := range []struct {
		name string
		wire string
	}{
		{
			name: "redirect",
			wire: strings.Replace(validHTTPProbeResponse,
				"200 OK", "302 Found", 1),
		},
		{
			name: "server_error",
			wire: strings.Replace(validHTTPProbeResponse,
				"200 OK", "500 Internal Server Error", 1),
		},
		{
			name: "unexpected_body",
			wire: strings.Replace(validHTTPProbeResponse,
				"PASS:", "FAIL:", 1),
		},
		{
			name: "missing_newline",
			wire: "HTTP/1.1 200 OK\r\nContent-Length: 27\r\n\r\n" +
				"PASS: native TCP networking",
		},
		{
			name: "additional_body",
			wire: "HTTP/1.1 200 OK\r\nContent-Length: 29\r\n\r\n" +
				"PASS: native TCP networking\nX",
		},
		{
			name: "malformed_status",
			wire: "invalid response\r\n\r\n",
		},
		{
			name: "truncated_body",
			wire: "HTTP/1.1 200 OK\r\nContent-Length: 28\r\n\r\nPASS:",
		},
		{
			name: "oversized_headers",
			wire: "HTTP/1.1 200 OK\r\nX-Oversized: " +
				strings.Repeat("x", 16384) +
				"\r\nContent-Length: 28\r\n\r\n" +
				"PASS: native TCP networking\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := newHTTPProbeTestConn(tc.wire)

			err := receiveHTTPProbeResponse(t.Context(), conn)

			if !errors.Is(err, errInvalidHTTPProbe) ||
				conn.reads == 0 ||
				conn.closed != 0 {
				t.Fatalf("invalid response error = %v", err)
			}
		})
	}
}

func TestHTTPProbeShortWrite(t *testing.T) {
	conn := newHTTPProbeTestConn(validHTTPProbeResponse)
	conn.shortWrite = true

	err := exchangeHTTPProbe(t.Context(), conn)

	if !errors.Is(err, io.ErrShortWrite) ||
		conn.reads != 0 ||
		conn.closed != 0 {
		t.Fatalf("short write error = %v", err)
	}
}

func TestHTTPProbeNetworkErrors(t *testing.T) {
	for _, readFailure := range []bool{false, true} {
		conn := newHTTPProbeTestConn(validHTTPProbeResponse)

		if readFailure {
			conn.readErr = errHTTPProbeTestFailure
		} else {
			conn.writeErr = errHTTPProbeTestFailure
		}

		err := exchangeHTTPProbe(t.Context(), conn)

		if !errors.Is(err, errHTTPProbeTestFailure) ||
			conn.closed != 0 {
			t.Fatalf("network error = %v", err)
		}
	}
}

func TestHTTPProbeCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	conn := newHTTPProbeTestConn(validHTTPProbeResponse)

	err := exchangeHTTPProbe(ctx, conn)

	if !errors.Is(err, context.Canceled) ||
		conn.writes != 0 ||
		conn.reads != 0 ||
		conn.closed != 0 {
		t.Fatalf("cancelled HTTP exchange: %v", err)
	}
}

func TestHTTPProbeInvalidDependencies(t *testing.T) {
	for _, operation := range []func(context.Context, net.Conn) error{
		sendHTTPProbeRequest,
		receiveHTTPProbeResponse,
		exchangeHTTPProbe,
	} {
		err := operation(t.Context(), nil)

		if !errors.Is(err, errInvalidProbeSocket) {
			t.Fatalf("invalid dependency error = %v", err)
		}
	}
}
