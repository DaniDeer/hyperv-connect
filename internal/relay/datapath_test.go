package relay

import (
	"bytes"
	"io"
	"testing"
	"time"
)

func TestLoopbackRelayDataPath(t *testing.T) {
	const payloadSize = 1024 * 1024

	client, relayA := newLoopbackPair(t)
	relayB, server := newLoopbackPair(t)

	deadline := time.Now().Add(5 * time.Second)

	for _, conn := range []interface {
		SetDeadline(time.Time) error
	}{client, relayA, relayB, server} {
		if err := conn.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}

	request := bytes.Repeat([]byte("C"), payloadSize)
	response := bytes.Repeat([]byte("S"), payloadSize)

	type result struct {
		name string
		n    int
		err  error
	}

	results := make(chan result, 4)

	// Transfer one bounded test message between
	// the two isolated loopback connections.
	go func() {
		data, err := io.ReadAll(
			io.LimitReader(relayA, payloadSize+1),
		)

		if err == nil && !bytes.Equal(data, request) {
			err = io.ErrUnexpectedEOF
		}

		n := 0

		if err == nil {
			n, err = relayB.Write(data)
		}

		if err == nil {
			err = relayB.CloseWrite()
		}

		results <- result{"request path", n, err}
	}()

	go func() {
		data, err := io.ReadAll(
			io.LimitReader(relayB, payloadSize+1),
		)

		if err == nil && !bytes.Equal(data, response) {
			err = io.ErrUnexpectedEOF
		}

		n := 0

		if err == nil {
			n, err = relayA.Write(data)
		}

		if err == nil {
			err = relayA.CloseWrite()
		}

		results <- result{"response path", n, err}
	}()

	go func() {
		data, err := io.ReadAll(
			io.LimitReader(server, payloadSize+1),
		)

		if err == nil && !bytes.Equal(data, request) {
			err = io.ErrUnexpectedEOF
		}

		if err == nil {
			_, err = server.Write(response)
		}

		if err == nil {
			err = server.CloseWrite()
		}

		results <- result{"server", len(data), err}
	}()

	go func() {
		_, err := client.Write(request)

		if err == nil {
			err = client.CloseWrite()
		}

		var data []byte

		if err == nil {
			data, err = io.ReadAll(
				io.LimitReader(client, payloadSize+1),
			)
		}

		if err == nil && !bytes.Equal(data, response) {
			err = io.ErrUnexpectedEOF
		}

		results <- result{"client", len(data), err}
	}()

	for i := 0; i < 4; i++ {
		select {
		case r := <-results:
			if r.err != nil {
				t.Errorf("%s: %v", r.name, r.err)
			}

			if r.n != payloadSize {
				t.Errorf(
					"%s: expected %d bytes, got %d",
					r.name, payloadSize, r.n,
				)
			}

			t.Logf("%s: %d bytes", r.name, r.n)

		case <-time.After(6 * time.Second):
			t.Fatal("data path did not terminate")
		}
	}
}
