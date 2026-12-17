package relay

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/session"
)

func TestActiveTransferCancellation(t *testing.T) {
	manager, err := session.New(1, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}

	parent, cancel := context.WithCancel(context.Background())
	defer cancel()

	ctx, release, err := manager.Acquire(parent)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	client, server := newLoopbackPair(t)

	cleanup := make(chan struct{})

	stop := context.AfterFunc(ctx, func() {
		defer close(cleanup)
		testutil.CloseResource(t, client)
		testutil.CloseResource(t, server)
	})
	defer stop()

	started := make(chan struct{})
	readDone := make(chan error, 1)
	writeDone := make(chan error, 1)

	go func() {
		buffer := make([]byte, 32*1024)
		first := true

		for {
			n, err := server.Read(buffer)

			if n > 0 && first {
				first = false
				close(started)
			}

			if err != nil {
				readDone <- err
				return
			}
		}
	}()

	go func() {
		buffer := make([]byte, 32*1024)

		for {
			if _, err := client.Write(buffer); err != nil {
				writeDone <- err
				return
			}
		}
	}()

	select {
	case <-started:
		t.Log("Active data transfer confirmed")
	case <-ctx.Done():
		t.Fatal("data transfer did not start")
	}

	cancel()

	for _, done := range []chan error{readDone, writeDone} {
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("expected transfer termination")
			}

			if !errors.Is(err, net.ErrClosed) &&
				!errors.Is(err, io.EOF) {
				t.Logf("Transfer terminated: %v", err)
			}

		case <-time.After(2 * time.Second):
			t.Fatal("transfer did not terminate")
		}
	}

	select {
	case <-cleanup:
	case <-time.After(2 * time.Second):
		t.Fatal("connection cleanup did not complete")
	}

	if manager.Active() != 1 {
		t.Fatal("session released prematurely")
	}

	release()

	if manager.Active() != 0 {
		t.Fatal("session slot not released")
	}

	_, nextRelease, err := manager.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer nextRelease()

	t.Log("Transfer terminated, connections closed, capacity recovered")
}
