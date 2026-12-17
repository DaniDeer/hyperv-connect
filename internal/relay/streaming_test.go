package relay

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"testing"
	"time"
)

func TestIncrementalTCPProcessing(t *testing.T) {
	const (
		payloadSize = 8 * 1024 * 1024
		bufferSize  = 32 * 1024
	)

	client, server := newLoopbackPair(t)

	deadline := time.Now().Add(5 * time.Second)

	if err := client.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	if err := server.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	chunk := bytes.Repeat([]byte("S"), bufferSize)

	expected := sha256.New()

	for i := 0; i < payloadSize/bufferSize; i++ {
		expected.Write(chunk)
	}

	writeDone := make(chan error, 1)
	firstChunkProcessed := make(chan struct{})

	go func() {
		for i := 0; i < payloadSize/bufferSize; i++ {
			if _, err := client.Write(chunk); err != nil {
				writeDone <- err
				return
			}

			if i == 0 {
				select {
				case <-firstChunkProcessed:
				case <-time.After(3 * time.Second):
					writeDone <- io.ErrNoProgress
					return
				}
			}
		}

		writeDone <- client.CloseWrite()
	}()

	buffer := make([]byte, bufferSize)
	actual := sha256.New()

	var received int64

	for {
		n, err := server.Read(buffer)

		if n > 0 {
			actual.Write(buffer[:n])

			if received == 0 {
				close(firstChunkProcessed)
			}

			received += int64(n)
		}

		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			t.Fatal(err)
		}
	}

	if err := <-writeDone; err != nil {
		t.Fatal(err)
	}

	if received != payloadSize {
		t.Fatalf(
			"expected %d bytes, received %d",
			payloadSize,
			received,
		)
	}

	if !bytes.Equal(actual.Sum(nil), expected.Sum(nil)) {
		t.Fatal("stream integrity mismatch")
	}

	t.Logf("Stream processed: %d bytes", received)
	t.Logf("Processing buffer: %d bytes", bufferSize)
	t.Log("Processing started before sender completed")
	t.Log("SHA256 payload integrity verified")
}
