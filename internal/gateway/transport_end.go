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

// localTransportAbortError marks a native transport read
// abort observed after runtime-owned transport closure began.
// The underlying native error remains available for inspection.
type localTransportAbortError struct {
	err error
}

func (e *localTransportAbortError) Error() string {
	return e.err.Error()
}

func (e *localTransportAbortError) Unwrap() error {
	return e.err
}

// TransportEndReason returns a bounded transport termination
// category without exposing underlying error details.
func TransportEndReason(err error, shuttingDown bool) string {
	if errors.Is(err, ErrRuntimeServiceFailure) {
		return "service_failed"
	}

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
		var localAbort *localTransportAbortError

		switch {
		case errors.As(err, &localAbort):
			return "shutdown_closed"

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
