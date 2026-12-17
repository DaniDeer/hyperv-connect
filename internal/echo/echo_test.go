package echo

import (
	"bytes"
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"
)

func TestPayloadBoundaries(t *testing.T) {
	const limit = 64 * 1024

	tests := []struct {
		name string
		size int
		want int
	}{
		{"below limit", 32 * 1024, 32 * 1024},
		{"exact limit", 64 * 1024, 64 * 1024},
		{"above limit", 128 * 1024, 64 * 1024},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			listener, err := net.Listen(
				"tcp4", "127.0.0.1:0",
			)
			if err != nil {
				t.Fatal(err)
			}
			defer testutil.CloseResource(t, listener)

			payload := bytes.Repeat(
				[]byte("a"), tt.size,
			)

			type result struct {
				n   int64
				err error
			}

			serverResult := make(chan result, 1)

			go func() {
				conn, err := listener.Accept()
				if err != nil {
					serverResult <- result{err: err}
					return
				}
				defer testutil.CloseResource(t, conn)

				ctx, cancel := context.WithTimeout(
					context.Background(),
					5*time.Second,
				)
				defer cancel()

				n, err := Serve(
					ctx,
					conn.(*net.TCPConn),
					limit,
				)

				serverResult <- result{n, err}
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

			writeResult := make(chan error, 1)

			go func() {
				_, err := io.Copy(
					conn,
					bytes.NewReader(payload),
				)
				if err == nil {
					err = conn.(*net.TCPConn).CloseWrite()
				}

				writeResult <- err
			}()

			response, err := io.ReadAll(
				io.LimitReader(conn, limit+1),
			)
			if err != nil {
				t.Fatal(err)
			}

			if err := <-writeResult; err != nil {
				t.Fatal(err)
			}

			if !bytes.Equal(
				response,
				payload[:tt.want],
			) {
				t.Fatalf(
					"expected %d bytes, received %d",
					tt.want,
					len(response),
				)
			}

			r := <-serverResult

			if r.err != nil {
				t.Fatal(r.err)
			}

			if r.n != int64(tt.want) {
				t.Fatalf(
					"unexpected echo count: %d",
					r.n,
				)
			}

			t.Logf(
				"Input=%d echoed=%d received=%d",
				tt.size,
				r.n,
				len(response),
			)
		})
	}
}
