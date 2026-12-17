package relay

import (
	"context"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

const BufferSize = 32 * 1024

// Connection represents a stream connection supporting half-close.
type Connection interface {
	net.Conn
	CloseWrite() error
}

// Result contains the number of bytes transferred in each direction.
type Result struct {
	LeftToRight int64
	RightToLeft int64
}

type transferResult struct {
	leftToRight bool
	bytes       int64
	err         error
}

// Relay transfers data bidirectionally without an additional
// idle timeout.
func Relay(
	ctx context.Context,
	left, right Connection,
) (Result, error) {
	return RelayWithIdleTimeout(ctx, left, right, 0)
}

// RelayWithIdleTimeout transfers data bidirectionally between
// two TCP connections.
//
// A zero idle timeout disables inactivity monitoring.
// A positive timeout applies to combined activity in both directions.
//
// Relay takes ownership of both connections and closes them before
// returning. A successful EOF is propagated using TCP half-close.
//
// Cancellation or a transfer error terminates both directions.
// Relay waits for all workers before returning.
func RelayWithIdleTimeout(
	parent context.Context,
	left, right Connection,
	idleTimeout time.Duration,
) (Result, error) {
	var result Result

	var closeOnce sync.Once

	closeConnections := func() {
		closeOnce.Do(func() {
			_ = left.Close()
			_ = right.Close()
		})
	}

	defer closeConnections()

	if idleTimeout < 0 {
		return result, fmt.Errorf(
			"invalid idle timeout: %s",
			idleTimeout,
		)
	}

	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)

	if err := context.Cause(ctx); err != nil {
		return result, err
	}

	cleanupDone := make(chan struct{})

	stop := context.AfterFunc(ctx, func() {
		defer close(cleanupDone)
		closeConnections()
	})

	defer func() {
		if !stop() {
			<-cleanupDone
		}
	}()

	var tracker *idleTracker

	if idleTimeout > 0 {
		tracker = &idleTracker{
			lastActivity: time.Now(),
		}

		idleDone := make(chan struct{})

		go func() {
			defer close(idleDone)

			watchIdle(
				ctx,
				idleTimeout,
				tracker,
				cancel,
			)
		}()

		defer func() {
			cancel(nil)
			<-idleDone
		}()
	}

	results := make(chan transferResult, 2)

	transfer := func(
		dst, src Connection,
		leftToRight bool,
	) {
		buffer := make([]byte, BufferSize)

		// Restrict the copy operation to Reader and Writer so
		// optional optimized copy methods cannot bypass the buffer.
		reader := struct{ io.Reader }{src}

		var writer io.Writer = struct{ io.Writer }{dst}

		if tracker != nil {
			writer = activityWriter{
				writer:  writer,
				tracker: tracker,
			}
		}

		n, err := io.CopyBuffer(writer, reader, buffer)

		if err == nil {
			err = dst.CloseWrite()
		}

		results <- transferResult{
			leftToRight: leftToRight,
			bytes:       n,
			err:         err,
		}
	}

	go transfer(right, left, true)
	go transfer(left, right, false)

	var transferErr error

	for i := 0; i < 2; i++ {
		r := <-results

		direction := "right to left"

		if r.leftToRight {
			result.LeftToRight = r.bytes
			direction = "left to right"
		} else {
			result.RightToLeft = r.bytes
		}

		if r.err != nil && transferErr == nil {
			transferErr = fmt.Errorf(
				"%s transfer: %w",
				direction,
				r.err,
			)

			closeConnections()
		}
	}

	if err := context.Cause(ctx); err != nil {
		return result, err
	}

	// Parent cancellation may already be visible before it
	// has propagated to the derived relay context.
	// Preserve an established relay cancellation cause.
	if err := context.Cause(parent); err != nil {
		return result, err
	}

	return result, transferErr
}
