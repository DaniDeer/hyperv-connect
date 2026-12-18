package gateway

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
)

// transportServeError identifies an error returned after
// the runtime transport has been established.
type transportServeError struct {
	err error
}

func (e *transportServeError) Error() string {
	return e.err.Error()
}

func (e *transportServeError) Unwrap() error {
	return e.err
}

// TransportEndReason returns a bounded transport termination
// category without exposing underlying error details.
func TransportEndReason(err error, shuttingDown bool) string {
	if err == nil {
		return "completed"
	}

	var established *transportServeError

	if !errors.As(err, &established) {
		return "setup_failed"
	}

	if errors.Is(err, io.EOF) {
		return "peer_eof"
	}

	if shuttingDown {
		switch {
		case errors.Is(err, context.Canceled):
			return "shutdown_cancelled"

		case errors.Is(err, net.ErrClosed),
			errors.Is(err, os.ErrClosed),
			errors.Is(err, io.ErrClosedPipe):
			return "shutdown_closed"
		}
	}

	return "transport_error"
}
