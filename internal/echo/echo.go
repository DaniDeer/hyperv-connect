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
	result, err := ServeWithStats(ctx, conn, maxBytes)
	return result.WrittenBytes, err
}

// Result describes the echo and shutdown drain phases.
type Result struct {
	ReadBytes      int64
	WrittenBytes   int64
	DiscardedBytes int64
}

// countingReader counts bytes actually consumed from its source.
type countingReader struct {
	reader io.Reader
	bytes  int64
}

func (r *countingReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.bytes += int64(n)
	return n, err
}

// ServeWithStats preserves the bounded echo behavior while
// distinguishing received, echoed and discarded bytes.
func ServeWithStats(
	ctx context.Context,
	conn Connection,
	maxBytes int64,
) (Result, error) {
	var result Result

	if maxBytes <= 0 {
		return result, fmt.Errorf("invalid payload limit")
	}

	if err := ctx.Err(); err != nil {
		return result, err
	}

	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return result, err
		}
	}

	reader := &countingReader{
		reader: io.LimitReader(conn, maxBytes),
	}

	n, err := io.Copy(conn, reader)

	result.ReadBytes = reader.bytes
	result.WrittenBytes = n

	if err != nil {
		return result, err
	}

	if err := conn.CloseWrite(); err != nil {
		return result, err
	}

	deadline := time.Now().Add(shutdownTimeout)

	if sessionDeadline, ok := ctx.Deadline(); ok &&
		sessionDeadline.Before(deadline) {
		deadline = sessionDeadline
	}

	if err := conn.SetReadDeadline(deadline); err != nil {
		return result, err
	}

	// Discard a bounded amount of remaining input.
	// Excess input must never be echoed.
	result.DiscardedBytes, err = io.Copy(
		io.Discard,
		io.LimitReader(conn, maxBytes),
	)

	return result, err
}
