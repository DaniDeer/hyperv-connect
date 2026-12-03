package relay

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"controlled-connectivity/internal/session"
)

func TestSessionConnectionLifecycle(t *testing.T) {
	manager, err := session.New(1, 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	client, err := net.DialTimeout(
		"tcp4",
		listener.Addr().String(),
		3*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	server, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	ctx, release, err := manager.Acquire(
		context.Background(),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	if manager.Active() != 1 {
		t.Fatal("expected one reserved session")
	}

	_, _, err = manager.Acquire(context.Background())
	if !errors.Is(err, session.ErrCapacity) {
		t.Fatalf("expected capacity rejection, got %v", err)
	}

	cleanup := make(chan struct{})

	stop := context.AfterFunc(ctx, func() {
		defer close(cleanup)
		server.Close()
		client.Close()
	})
	defer stop()

	select {
	case <-cleanup:
		t.Log("TCP connections closed after session timeout")

	case <-time.After(3 * time.Second):
		t.Fatal("connection cleanup did not complete")
	}

	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("unexpected context result: %v", ctx.Err())
	}

	if manager.Active() != 1 {
		t.Fatal("session released before explicit cleanup")
	}

	for _, conn := range []net.Conn{client, server} {
		_, err := conn.Write([]byte("closed"))
		if !errors.Is(err, net.ErrClosed) {
			t.Fatalf("expected closed connection, got %v", err)
		}
	}

	release()

	if manager.Active() != 0 {
		t.Fatal("session slot was not released")
	}

	_, nextRelease, err := manager.Acquire(
		context.Background(),
	)
	if err != nil {
		t.Fatalf("session recovery failed: %v", err)
	}
	defer nextRelease()

	t.Log("Session capacity successfully recovered")
}
