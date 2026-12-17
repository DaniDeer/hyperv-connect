package relay

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/session"
)

func newLoopbackPair(t *testing.T) (*net.TCPConn, *net.TCPConn) {
	t.Helper()

	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{
		IP: net.IPv4(127, 0, 0, 1),
	})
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
	t.Cleanup(func() { testutil.CloseResource(t, client) })

	server, err := listener.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testutil.CloseResource(t, server) })

	return client.(*net.TCPConn), server
}

func TestIntegratedTransportLifecycle(t *testing.T) {
	const payloadSize = 1024 * 1024

	manager, err := session.New(1, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}

	ctx, release, err := manager.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	clientA, serverA := newLoopbackPair(t)
	clientB, serverB := newLoopbackPair(t)

	connections := []*net.TCPConn{
		clientA, serverA,
		clientB, serverB,
	}

	deadline, _ := ctx.Deadline()

	for _, conn := range connections {
		if err := conn.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}

	cleanup := make(chan struct{})

	stop := context.AfterFunc(ctx, func() {
		defer close(cleanup)

		for _, conn := range connections {
			testutil.CloseResource(t, conn)
		}
	})
	defer stop()

	type result struct {
		name string
		err  error
	}

	results := make(chan result, 4)

	exchange := func(
		name string,
		conn *net.TCPConn,
		outgoing, incoming []byte,
	) {
		writeDone := make(chan error, 1)

		go func() {
			_, err := io.Copy(
				conn,
				bytes.NewReader(outgoing),
			)
			if err == nil {
				err = conn.CloseWrite()
			}
			writeDone <- err
		}()

		received, readErr := io.ReadAll(
			io.LimitReader(conn, payloadSize+1),
		)

		writeErr := <-writeDone

		err := errors.Join(readErr, writeErr)

		if err == nil && !bytes.Equal(received, incoming) {
			err = errors.New("payload mismatch")
		}

		results <- result{name, err}
	}

	payloadA := bytes.Repeat([]byte("A"), payloadSize)
	payloadB := bytes.Repeat([]byte("B"), payloadSize)

	go exchange("A client", clientA, payloadA, payloadB)
	go exchange("A server", serverA, payloadB, payloadA)
	go exchange("B client", clientB, payloadA, payloadB)
	go exchange("B server", serverB, payloadB, payloadA)

	for i := 0; i < 4; i++ {
		select {
		case r := <-results:
			if r.err != nil {
				t.Fatalf("%s: %v", r.name, r.err)
			}
			t.Logf("%s: payload integrity verified", r.name)

		case <-ctx.Done():
			t.Fatal("transport deadline exceeded")
		}
	}

	for _, conn := range connections {
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
	}

	release()

	if manager.Active() != 0 {
		t.Fatal("session slot not released")
	}

	select {
	case <-cleanup:
		t.Log("Connection cleanup completed")
	case <-time.After(2 * time.Second):
		t.Fatal("cleanup callback did not terminate")
	}

	_, nextRelease, err := manager.Acquire(context.Background())
	if err != nil {
		t.Fatalf("session recovery failed: %v", err)
	}
	defer nextRelease()

	t.Log("Session capacity recovered")
}
