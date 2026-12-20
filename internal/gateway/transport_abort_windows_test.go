//go:build windows

package gateway

import (
	"bufio"
	"errors"
	"io"
	"net"
	"os"
	"syscall"
	"testing"
)

type abortTestReader struct {
	err error
}

func (r abortTestReader) Read(_ []byte) (int, error) {
	return 0, r.err
}

func TestHVSockShutdownReadAbort(t *testing.T) {
	nativeAbort := &net.OpError{
		Op:  "read",
		Net: "hvsock",
		Err: os.NewSyscallError(
			"wsarecv",
			syscall.WSAECONNABORTED,
		),
	}

	tests := []struct {
		name         string
		err          error
		closeStarted bool
		shuttingDown bool
		want         string
	}{
		{
			name:         "controlled native shutdown",
			err:          nativeAbort,
			closeStarted: true,
			shuttingDown: true,
			want:         "shutdown_closed",
		},
		{
			name:         "shutdown before local close",
			err:          nativeAbort,
			shuttingDown: true,
			want:         "transport_error",
		},
		{
			name: "unexpected native abort",
			err:  nativeAbort,
			want: "transport_error",
		},
		{
			name:         "local close without host shutdown",
			err:          nativeAbort,
			closeStarted: true,
			want:         "transport_error",
		},
		{
			name:         "unwrapped Windows error",
			err:          syscall.WSAECONNABORTED,
			closeStarted: true,
			shuttingDown: true,
			want:         "transport_error",
		},
		{
			name: "different network type",
			err: &net.OpError{
				Op:  "read",
				Net: "tcp",
				Err: syscall.WSAECONNABORTED,
			},
			closeStarted: true,
			shuttingDown: true,
			want:         "transport_error",
		},
		{
			name: "different operation",
			err: &net.OpError{
				Op:  "write",
				Net: "hvsock",
				Err: syscall.WSAECONNABORTED,
			},
			closeStarted: true,
			shuttingDown: true,
			want:         "transport_error",
		},
		{
			name: "different Windows error",
			err: &net.OpError{
				Op:  "read",
				Net: "hvsock",
				Err: syscall.WSAECONNRESET,
			},
			closeStarted: true,
			shuttingDown: true,
			want:         "transport_error",
		},
		{
			name:         "truncated frame",
			err:          io.ErrUnexpectedEOF,
			closeStarted: true,
			shuttingDown: true,
			want:         "transport_error",
		},
		{
			name:         "regular peer EOF",
			err:          io.EOF,
			closeStarted: true,
			shuttingDown: true,
			want:         "peer_eof",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn := &bufferedConn{
				reader: bufio.NewReader(
					abortTestReader{err: tt.err},
				),
			}

			conn.shutdownCloseStarted.Store(tt.closeStarted)

			var buffer [16]byte

			_, err := conn.Read(buffer[:])

			if !errors.Is(err, tt.err) {
				t.Fatal("underlying transport error was not preserved")
			}

			got := TransportEndReason(
				&transportServeError{err: err},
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
