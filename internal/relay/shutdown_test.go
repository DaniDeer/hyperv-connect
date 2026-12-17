package relay

import (
	"bytes"
	"io"
	"net"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"
)

func TestGracefulTCPShutdown(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, listener)

	payload := bytes.Repeat([]byte("a"), 64*1024)
	serverResult := make(chan error, 1)

	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverResult <- err
			return
		}
		defer testutil.CloseResource(t, conn)

		if err := conn.SetDeadline(
			time.Now().Add(5 * time.Second),
		); err != nil {
			serverResult <- err
			return
		}

		received, err := io.ReadAll(
			io.LimitReader(conn, int64(len(payload)+1)),
		)
		if err != nil {
			serverResult <- err
			return
		}

		_, err = conn.Write(received)
		if err != nil {
			serverResult <- err
			return
		}

		serverResult <- conn.(*net.TCPConn).CloseWrite()
	}()

	conn, err := net.DialTimeout(
		"tcp4",
		listener.Addr().String(),
		3*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, conn)

	if err := conn.SetDeadline(
		time.Now().Add(5 * time.Second),
	); err != nil {
		t.Fatal(err)
	}

	n, err := conn.Write(payload)
	if err != nil {
		t.Fatal(err)
	}
	if n != len(payload) {
		t.Fatalf("short write: %d bytes", n)
	}

	if err := conn.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}

	response, err := io.ReadAll(
		io.LimitReader(conn, int64(len(payload)+1)),
	)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(response, payload) {
		t.Fatalf(
			"payload mismatch: sent=%d received=%d",
			len(payload),
			len(response),
		)
	}

	if err := <-serverResult; err != nil {
		t.Fatal(err)
	}

	t.Logf(
		"Complete payload received after half-close: %d bytes",
		len(response),
	)
}
