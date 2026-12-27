package networkprobe

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestHTTPProbeResponseSizeBoundary(t *testing.T) {
	const prefix = "HTTP/1.1 200 OK\r\nX-Padding: "
	const suffix = "\r\nContent-Length: 28\r\n\r\n" +
		"PASS: native TCP networking\n"

	for _, size := range []int{16384, 16385} {
		padding := size - len(prefix) - len(suffix)

		wire := prefix + strings.Repeat("x", padding) + suffix

		conn := newHTTPProbeTestConn(wire)

		err := receiveHTTPProbeResponse(t.Context(), conn)

		if size == 16384 && err != nil {
			t.Fatalf("maximum-sized response rejected: %v", err)
		}

		if size == 16385 && !errors.Is(err, errInvalidHTTPProbe) {
			t.Fatalf("oversized response accepted: %v", err)
		}

		if conn.closed != 0 {
			t.Fatal("caller-owned socket closed")
		}
	}
}

func TestHTTPProbeBoundedHeaderConsumption(t *testing.T) {
	wire := "HTTP/1.1 200 OK\r\nX-Oversized: " +
		strings.Repeat("x", 65536) +
		"\r\nContent-Length: 28\r\n\r\n" +
		"PASS: native TCP networking\n"

	conn := newHTTPProbeTestConn(wire)

	err := receiveHTTPProbeResponse(t.Context(), conn)

	if !errors.Is(err, errInvalidHTTPProbe) {
		t.Fatalf("oversized response error = %v", err)
	}

	consumed := len(wire) - conn.response.Len()

	if consumed > httpProbeMaxResponseBytes+1 {
		t.Fatalf("unbounded header consumption: %d bytes", consumed)
	}
}

func TestHTTPProbeBoundedBodyConsumption(t *testing.T) {
	wire := "HTTP/1.1 200 OK\r\nContent-Length: 65536\r\n\r\n" +
		strings.Repeat("x", 65536)

	conn := newHTTPProbeTestConn(wire)

	err := receiveHTTPProbeResponse(t.Context(), conn)

	if !errors.Is(err, errInvalidHTTPProbe) {
		t.Fatalf("oversized body error = %v", err)
	}

	consumed := len(wire) - conn.response.Len()

	if consumed > httpProbeMaxResponseBytes+1 {
		t.Fatalf("unbounded body consumption: %d bytes", consumed)
	}
}

func TestHTTPProbeCancellationDuringIO(t *testing.T) {
	client, server := net.Pipe()

	closeProbeTestResource(t, client)
	closeProbeTestResource(t, server)

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()

	err := exchangeHTTPProbe(ctx, client)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocked HTTP exchange: %v", err)
	}
}

// serveHTTPProbeTest serves two independent exchanges on one
// connection to verify that HTTP parsing preserves socket ownership.
func serveHTTPProbeTest(listener *net.TCPListener) (resultErr error) {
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

	for range 2 {
		request := make([]byte, len(expectedHTTPProbeRequest))

		if _, err := io.ReadFull(conn, request); err != nil {
			return err
		}

		if string(request) != expectedHTTPProbeRequest {
			return errors.New("unexpected native HTTP request")
		}

		if _, err := io.Copy(
			conn,
			strings.NewReader(validHTTPProbeResponse),
		); err != nil {
			return err
		}
	}

	return nil
}

func TestHTTPProbeNativeExchange(t *testing.T) {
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
		done <- serveHTTPProbeTest(listener)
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

	if err := exchangeHTTPProbe(ctx, conn); err != nil {
		t.Fatal(err)
	}

	if err := sendHTTPProbeRequest(ctx, conn); err != nil {
		t.Fatal(err)
	}

	if err := receiveHTTPProbeResponse(ctx, conn); err != nil {
		t.Fatal(err)
	}

	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
