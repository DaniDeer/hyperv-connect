package relay

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/session"
)

func TestRelayFullDuplexStreaming(t *testing.T) {
	const payloadSize = 8 * 1024 * 1024

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	client, left := newLoopbackPair(t)
	right, server := newLoopbackPair(t)

	deadline, _ := ctx.Deadline()

	for _, conn := range []*net.TCPConn{
		client, left, right, server,
	} {
		if err := conn.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}

	type outcome struct {
		result Result
		err    error
	}

	relayDone := make(chan outcome, 1)

	go func() {
		result, err := Relay(ctx, left, right)
		relayDone <- outcome{result, err}
	}()

	request := bytes.Repeat([]byte("C"), payloadSize)
	response := bytes.Repeat([]byte("S"), payloadSize)

	requestHash := sha256.Sum256(request)
	responseHash := sha256.Sum256(response)

	firstRequestReceived := make(chan struct{})
	firstResponseReceived := make(chan struct{})

	exchange := func(
		conn *net.TCPConn,
		outgoing []byte,
		expected [sha256.Size]byte,
		peerStarted <-chan struct{},
		localStarted chan<- struct{},
	) error {
		writeDone := make(chan error, 1)

		go func() {
			_, err := io.Copy(
				conn,
				bytes.NewReader(outgoing[:BufferSize]),
			)

			if err != nil {
				writeDone <- err
				return
			}

			// The peer must receive data before this sender
			// completes its stream.
			select {
			case <-peerStarted:
			case <-ctx.Done():
				writeDone <- ctx.Err()
				return
			}

			_, err = io.Copy(
				conn,
				bytes.NewReader(outgoing[BufferSize:]),
			)

			if err == nil {
				err = conn.CloseWrite()
			}

			writeDone <- err
		}()

		hash := sha256.New()
		buffer := make([]byte, BufferSize)

		var received int64

		for {
			n, err := conn.Read(buffer)

			if n > 0 {
				_, _ = hash.Write(buffer[:n])

				if received == 0 {
					close(localStarted)
				}

				received += int64(n)
			}

			if errors.Is(err, io.EOF) {
				break
			}

			if err != nil {
				return err
			}
		}

		if err := <-writeDone; err != nil {
			return err
		}

		if received != payloadSize {
			return errors.New("unexpected payload size")
		}

		if !bytes.Equal(hash.Sum(nil), expected[:]) {
			return errors.New("payload integrity mismatch")
		}

		return nil
	}

	exchanges := make(chan error, 2)

	go func() {
		exchanges <- exchange(
			client,
			request,
			responseHash,
			firstRequestReceived,
			firstResponseReceived,
		)
	}()

	go func() {
		exchanges <- exchange(
			server,
			response,
			requestHash,
			firstResponseReceived,
			firstRequestReceived,
		)
	}()

	for i := 0; i < 2; i++ {
		select {
		case err := <-exchanges:
			if err != nil {
				t.Fatal(err)
			}

		case <-ctx.Done():
			t.Fatal("full-duplex streaming timed out")
		}
	}

	select {
	case r := <-relayDone:
		if r.err != nil {
			t.Fatal(r.err)
		}

		if r.result.LeftToRight != payloadSize ||
			r.result.RightToLeft != payloadSize {
			t.Fatalf("unexpected relay counters: %+v", r.result)
		}

		t.Logf("Left to right: %d bytes", r.result.LeftToRight)
		t.Logf("Right to left: %d bytes", r.result.RightToLeft)

	case <-ctx.Done():
		t.Fatal("relay did not terminate")
	}

	t.Log("Full-duplex streaming verified")
	t.Log("Incremental delivery verified in both directions")
	t.Log("SHA256 payload integrity verified")
	t.Log("TCP half-close propagation verified")
}

func TestRelayCancellationAndSessionRecovery(t *testing.T) {
	manager, err := session.New(1, 10*time.Second)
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

	client, left := newLoopbackPair(t)
	right, server := newLoopbackPair(t)

	deadline, _ := ctx.Deadline()

	for _, conn := range []*net.TCPConn{
		client, left, right, server,
	} {
		if err := conn.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}

	relayDone := make(chan error, 1)

	go func() {
		_, err := Relay(ctx, left, right)
		relayDone <- err
	}()

	payload := bytes.Repeat([]byte("X"), BufferSize)
	received := make([]byte, len(payload))

	if _, err := client.Write(payload); err != nil {
		t.Fatal(err)
	}

	if _, err := io.ReadFull(server, received); err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(payload, received) {
		t.Fatal("relay payload mismatch")
	}

	t.Log("Active relay data path confirmed")

	cancel()

	select {
	case err := <-relayDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context cancellation, got %v", err)
		}

	case <-time.After(2 * time.Second):
		t.Fatal("relay did not terminate after cancellation")
	}

	for _, conn := range []*net.TCPConn{left, right} {
		if err := conn.SetDeadline(time.Now()); !errors.Is(
			err,
			net.ErrClosed,
		) {
			t.Fatalf("expected closed connection, got %v", err)
		}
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
		t.Fatalf("session capacity recovery failed: %v", err)
	}
	defer nextRelease()

	t.Log("Both relay directions terminated")
	t.Log("Both relay connections closed")
	t.Log("Session capacity recovered")
}
