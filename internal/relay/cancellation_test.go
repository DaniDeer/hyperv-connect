package relay

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"
)

func TestBlockedReadCancellation(t *testing.T) {
	listener, err := net.Listen(
		"tcp4", "127.0.0.1:0",
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, listener)

	client, err := net.DialTimeout(
		"tcp4",
		listener.Addr().String(),
		3*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, client)

	server, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, server)

	ctx, cancel := context.WithCancel(
		context.Background(),
	)
	defer cancel()

	stop := context.AfterFunc(ctx, func() {
		testutil.CloseResource(t, server)
	})
	defer stop()

	started := make(chan struct{})
	done := make(chan error, 1)

	go func() {
		buffer := make([]byte, 1024)
		close(started)

		_, err := server.Read(buffer)
		done <- err
	}()

	<-started
	cancel()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected read interruption")
		}

		t.Logf(
			"Read terminated after cancellation: %v",
			err,
		)

	case <-time.After(2 * time.Second):
		t.Fatal("blocked read did not terminate")
	}
}

func TestWriteCancellation(t *testing.T) {
	listener, err := net.Listen(
		"tcp4", "127.0.0.1:0",
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, listener)

	client, err := net.DialTimeout(
		"tcp4",
		listener.Addr().String(),
		3*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, client)

	server, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, server)

	tcp := client.(*net.TCPConn)

	if err := tcp.SetWriteBuffer(4096); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(
		context.Background(),
	)
	defer cancel()

	stop := context.AfterFunc(ctx, func() {
		testutil.CloseResource(t, client)
	})
	defer stop()

	started := make(chan struct{})
	done := make(chan error, 1)

	go func() {
		payload := make([]byte, 1024*1024)
		close(started)

		for {
			if _, err := client.Write(payload); err != nil {
				done <- err
				return
			}
		}
	}()

	<-started
	cancel()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected write interruption")
		}

		t.Logf(
			"Write terminated after cancellation: %v",
			err,
		)

	case <-time.After(2 * time.Second):
		t.Fatal("write operation did not terminate")
	}
}
