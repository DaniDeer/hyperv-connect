package relay

import (
	"bytes"
	"io"
	"net"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"
)

func TestBidirectionalTCPTransfer(t *testing.T) {
	const payloadSize = 1024 * 1024

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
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

	clientTCP := client.(*net.TCPConn)
	serverTCP := server.(*net.TCPConn)

	deadline := time.Now().Add(5 * time.Second)

	for _, conn := range []*net.TCPConn{clientTCP, serverTCP} {
		if err := conn.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}

	clientPayload := bytes.Repeat([]byte("C"), payloadSize)
	serverPayload := bytes.Repeat([]byte("S"), payloadSize)

	type result struct {
		direction string
		n         int64
		err       error
	}

	results := make(chan result, 4)

	write := func(
		direction string,
		conn *net.TCPConn,
		payload []byte,
	) {
		n, err := io.Copy(conn, bytes.NewReader(payload))
		if err == nil {
			err = conn.CloseWrite()
		}

		results <- result{direction, n, err}
	}

	read := func(
		direction string,
		conn *net.TCPConn,
		expected []byte,
	) {
		received, err := io.ReadAll(
			io.LimitReader(conn, payloadSize+1),
		)

		if err == nil && !bytes.Equal(received, expected) {
			err = io.ErrUnexpectedEOF
		}

		results <- result{
			direction,
			int64(len(received)),
			err,
		}
	}

	go write("client sent", clientTCP, clientPayload)
	go write("server sent", serverTCP, serverPayload)
	go read("client received", clientTCP, serverPayload)
	go read("server received", serverTCP, clientPayload)

	for i := 0; i < 4; i++ {
		select {
		case r := <-results:
			if r.err != nil {
				t.Errorf("%s: %v", r.direction, r.err)
			}

			if r.n != payloadSize {
				t.Errorf(
					"%s: expected %d bytes, got %d",
					r.direction,
					payloadSize,
					r.n,
				)
			}

			t.Logf("%s: %d bytes", r.direction, r.n)

		case <-time.After(6 * time.Second):
			t.Fatal("bidirectional transfer did not terminate")
		}
	}
}
