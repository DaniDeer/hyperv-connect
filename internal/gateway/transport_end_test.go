package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"testing"
)

func TestTransportEndReason(t *testing.T) {
	tests := []struct {
		name         string
		err          error
		shuttingDown bool
		want         string
	}{
		{
			name: "completed",
			want: "completed",
		},
		{
			name: "runtime service failure",
			err:  ErrRuntimeServiceFailure,
			want: "service_failed",
		},
		{
			name:         "service failure during host shutdown",
			err:          ErrRuntimeServiceFailure,
			shuttingDown: true,
			want:         "service_failed",
		},
		{
			name: "handshake EOF",
			err:  io.EOF,
			want: "setup_failed",
		},
		{
			name: "peer EOF",
			err:  &transportServeError{err: io.EOF},
			want: "peer_eof",
		},
		{
			name: "wrapped peer EOF",
			err: &transportServeError{
				err: fmt.Errorf("sensitive detail: %w", io.EOF),
			},
			want: "peer_eof",
		},
		{
			name:         "closed socket during shutdown",
			err:          &transportServeError{err: net.ErrClosed},
			shuttingDown: true,
			want:         "shutdown_closed",
		},
		{
			name:         "closed file during shutdown",
			err:          &transportServeError{err: os.ErrClosed},
			shuttingDown: true,
			want:         "shutdown_closed",
		},
		{
			name:         "closed pipe during shutdown",
			err:          &transportServeError{err: io.ErrClosedPipe},
			shuttingDown: true,
			want:         "shutdown_closed",
		},
		{
			name: "unexpected socket closure",
			err:  &transportServeError{err: net.ErrClosed},
			want: "transport_error",
		},
		{
			name:         "controlled cancellation",
			err:          &transportServeError{err: context.Canceled},
			shuttingDown: true,
			want:         "shutdown_cancelled",
		},
		{
			name: "unexpected cancellation",
			err:  &transportServeError{err: context.Canceled},
			want: "transport_error",
		},
		{
			name:         "truncated frame during shutdown",
			err:          &transportServeError{err: io.ErrUnexpectedEOF},
			shuttingDown: true,
			want:         "transport_error",
		},
		{
			name:         "deadline exceeded",
			err:          &transportServeError{err: context.DeadlineExceeded},
			shuttingDown: true,
			want:         "transport_error",
		},
		{
			name: "unknown error during shutdown",
			err: &transportServeError{
				err: errors.New("sensitive network error"),
			},
			shuttingDown: true,
			want:         "transport_error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TransportEndReason(
				tt.err,
				tt.shuttingDown,
			)

			if got != tt.want {
				t.Errorf(
					"transport end reason = %q, want %q",
					got,
					tt.want,
				)
			}
		})
	}
}
