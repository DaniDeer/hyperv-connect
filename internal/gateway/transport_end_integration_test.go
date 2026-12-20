package gateway

import (
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"

	"github.com/containers/gvisor-tap-vsock/pkg/tap"
)

type transportEndTestConn struct {
	net.Conn
	reader *strings.Reader
}

func (c *transportEndTestConn) Read(p []byte) (int, error) {
	return c.reader.Read(p)
}

func (*transportEndTestConn) SetDeadline(time.Time) error {
	return nil
}

func TestRuntimeTransportEndClassification(t *testing.T) {
	const handshake = "POST /connect HTTP/1.1\r\n" +
		"Host: hyperv-connect\r\n" +
		"Content-Length: 0\r\n\r\n"

	tests := []struct {
		name      string
		input     string
		wantError error
		want      string
	}{
		{
			name:      "missing handshake",
			wantError: io.EOF,
			want:      "setup_failed",
		},
		{
			name:      "established transport EOF",
			input:     handshake,
			wantError: io.EOF,
			want:      "peer_eof",
		},
		{
			name:      "truncated frame header",
			input:     handshake + "\x00",
			wantError: io.ErrUnexpectedEOF,
			want:      "transport_error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			local, remote := net.Pipe()

			t.Cleanup(func() {
				_ = local.Close()
				_ = remote.Close()
			})

			conn := &transportEndTestConn{
				Conn:   local,
				reader: strings.NewReader(tt.input),
			}

			r := &Runtime{
				logger:        slog.New(slog.DiscardHandler),
				lifecycle:     lifecycle.New(t.Context()),
				networkSwitch: tap.NewSwitch(false),
			}

			t.Cleanup(r.lifecycle.Stop)

			err := r.Serve(conn)

			if !errors.Is(err, tt.wantError) {
				t.Fatalf("underlying error not preserved: %v", err)
			}

			if got := TransportEndReason(err, false); got != tt.want {
				t.Errorf(
					"termination reason = %q, want %q",
					got,
					tt.want,
				)
			}
		})
	}
}
