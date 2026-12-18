//go:build windows

package gateway

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"

	"github.com/containers/gvisor-tap-vsock/pkg/tap"
)

type shutdownAbortConn struct {
	net.Conn
	handshake   *strings.Reader
	readStarted chan struct{}
	closed      chan struct{}
	closeOnce   sync.Once
	readOnce    sync.Once
}

func (c *shutdownAbortConn) Read(p []byte) (int, error) {
	if c.handshake.Len() > 0 {
		return c.handshake.Read(p)
	}

	c.readOnce.Do(func() {
		close(c.readStarted)
	})

	<-c.closed

	return 0, &net.OpError{
		Op:  "read",
		Net: "hvsock",
		Err: os.NewSyscallError(
			"wsarecv",
			syscall.WSAECONNABORTED,
		),
	}
}

func (c *shutdownAbortConn) Close() error {
	c.closeOnce.Do(func() {
		close(c.closed)
	})

	return c.Conn.Close()
}

func (*shutdownAbortConn) SetDeadline(time.Time) error {
	return nil
}

func TestRuntimeHVSockShutdownAbort(t *testing.T) {
	const handshake = "POST /connect HTTP/1.1\r\n" +
		"Host: hyperv-connect\r\n" +
		"Content-Length: 0\r\n\r\n"

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	local, remote := net.Pipe()

	conn := &shutdownAbortConn{
		Conn:        local,
		handshake:   strings.NewReader(handshake),
		readStarted: make(chan struct{}),
		closed:      make(chan struct{}),
	}

	t.Cleanup(func() {
		_ = conn.Close()
		_ = remote.Close()
	})

	r := &Runtime{
		logger:        slog.New(slog.DiscardHandler),
		lifecycle:     lifecycle.New(ctx),
		networkSwitch: tap.NewSwitch(false),
	}

	t.Cleanup(r.lifecycle.Stop)

	result := make(chan error, 1)

	go func() {
		result <- r.Serve(conn)
	}()

	select {
	case <-conn.readStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("transport read did not start")
	}

	// Trigger the actual runtime-owned transport close.
	cancel()

	select {
	case err := <-result:
		if !errors.Is(err, syscall.WSAECONNABORTED) {
			t.Fatal("native transport abort was not preserved")
		}

		if got := TransportEndReason(err, true); got != "shutdown_closed" {
			t.Errorf("transport end reason = %q, want shutdown_closed", got)
		}

		if got := TransportEndReason(err, false); got != "transport_error" {
			t.Errorf("transport end reason = %q, want transport_error", got)
		}

	case <-time.After(5 * time.Second):
		t.Fatal("runtime transport did not terminate")
	}
}
