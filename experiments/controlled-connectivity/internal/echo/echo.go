package echo

import (
	"context"
	"fmt"
	"io"
	"net"
	"time"
)

const shutdownTimeout = 2 * time.Second

type Connection interface {
	net.Conn
	CloseWrite() error
}

// Serve echoes a bounded payload and attempts graceful shutdown.
func Serve(
	ctx context.Context,
	conn Connection,
	maxBytes int64,
) (int64, error) {
	if maxBytes <= 0 {
		return 0, fmt.Errorf("invalid payload limit")
	}

	if err := ctx.Err(); err != nil {
		return 0, err
	}

	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return 0, err
		}
	}

	n, err := io.Copy(
		conn,
		io.LimitReader(conn, maxBytes),
	)
	if err != nil {
		return n, err
	}

	if err := conn.CloseWrite(); err != nil {
		return n, err
	}

	deadline := time.Now().Add(shutdownTimeout)

	if sessionDeadline, ok := ctx.Deadline(); ok &&
		sessionDeadline.Before(deadline) {
		deadline = sessionDeadline
	}

	if err := conn.SetReadDeadline(deadline); err != nil {
		return n, err
	}

	// Discard a bounded amount of remaining input.
	// Excess input must never be echoed.
	_, err = io.Copy(
		io.Discard,
		io.LimitReader(conn, maxBytes),
	)

	return n, err
}
