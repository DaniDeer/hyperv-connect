package networkprobe

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
)

const (
	httpProbeMaxResponseBytes = 16 * 1024
	httpProbeResponseBody     = "PASS: native TCP networking\n"

	httpProbeRequest = "GET / HTTP/1.1\r\n" +
		"Host: gateway.hyperv-connect.test\r\n" +
		"Connection: keep-alive\r\n\r\n"
)

var errInvalidHTTPProbe = errors.New("network probe: invalid HTTP response")

// writeHTTPProbeRequest publishes exactly one canonical request.
func writeHTTPProbeRequest(conn net.Conn) error {
	written, err := io.WriteString(conn, httpProbeRequest)
	if err != nil {
		return err
	}

	if written != len(httpProbeRequest) {
		return io.ErrShortWrite
	}

	return nil
}

// readHTTPProbeResponse validates the HTTP status, framing,
// complete response size and canonical response body.
//
// The caller retains ownership of the underlying connection.
func readHTTPProbeResponse(conn net.Conn) (resultErr error) {
	limited := &io.LimitedReader{
		R: conn,
		N: httpProbeMaxResponseBytes + 1,
	}

	response, err := http.ReadResponse(
		bufio.NewReader(limited),
		&http.Request{Method: http.MethodGet},
	)
	if err != nil {
		return errors.Join(errInvalidHTTPProbe, err)
	}

	defer func() {
		resultErr = errors.Join(resultErr, response.Body.Close())

		if limited.N == 0 {
			resultErr = errors.Join(resultErr, errInvalidHTTPProbe)
		}
	}()

	if response.StatusCode != http.StatusOK {
		return errInvalidHTTPProbe
	}

	if response.ContentLength >= 0 &&
		response.ContentLength != int64(len(httpProbeResponseBody)) {
		return errInvalidHTTPProbe
	}

	body, err := io.ReadAll(io.LimitReader(
		response.Body,
		int64(len(httpProbeResponseBody))+1,
	))
	if err != nil {
		return errors.Join(errInvalidHTTPProbe, err)
	}

	if string(body) != httpProbeResponseBody ||
		limited.N == 0 {
		return errInvalidHTTPProbe
	}

	return nil
}

// sendHTTPProbeRequest sends one canonical HTTP request without
// consuming the response or acquiring ownership of the socket.
func sendHTTPProbeRequest(ctx context.Context, conn net.Conn) error {
	return runProbeIO(ctx, conn, writeHTTPProbeRequest)
}

// receiveHTTPProbeResponse independently validates one bounded
// HTTP response without closing the supplied connection.
func receiveHTTPProbeResponse(ctx context.Context, conn net.Conn) error {
	return runProbeIO(ctx, conn, readHTTPProbeResponse)
}

// exchangeHTTPProbe completes the request and response exchange
// under one bounded socket operation.
func exchangeHTTPProbe(ctx context.Context, conn net.Conn) error {
	return runProbeIO(ctx, conn, func(socket net.Conn) error {
		if err := writeHTTPProbeRequest(socket); err != nil {
			return err
		}

		return readHTTPProbeResponse(socket)
	})
}
