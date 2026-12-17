package relay

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"
)

const datagramTimeoutBackoff = 10 * time.Millisecond

// DatagramTransfer records successfully forwarded datagrams.
type DatagramTransfer struct {
	Datagrams uint64
	Bytes     uint64
}

// DatagramResult records transfers in both directions.
type DatagramResult struct {
	LeftToRight DatagramTransfer
	RightToLeft DatagramTransfer
}

type datagramTransferResult struct {
	leftToRight bool
	transfer    DatagramTransfer
}

// RelayDatagrams forwards datagrams between two independent flows.
//
// The relay owns both endpoints for its entire lifetime.
// Successful transfers in either direction reset the idle timer.
// Cancellation or a terminal transfer error closes both endpoints.
func RelayDatagrams(
	parent context.Context,
	left DatagramConnection,
	right DatagramConnection,
	idleTimeout time.Duration,
) (DatagramResult, error) {
	var result DatagramResult

	if left == nil || right == nil {
		return result, fmt.Errorf("datagram endpoints required")
	}

	if idleTimeout <= 0 {
		return result, fmt.Errorf("positive idle timeout required")
	}

	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)

	tracker := &idleTracker{
		lastActivity: time.Now(),
	}

	results := make(chan datagramTransferResult, 2)

	watcherDone := make(chan struct{})

	go func() {
		defer close(watcherDone)
		watchIdle(ctx, idleTimeout, tracker, cancel)
	}()

	// Endpoint cancellation also terminates the owning relay.
	stopLeft := context.AfterFunc(left.Context(), func() { //nolint:contextcheck // The independent left endpoint cancellation terminates the relay.
		cancel(context.Cause(left.Context()))
	})
	defer stopLeft()

	stopRight := context.AfterFunc(right.Context(), func() { //nolint:contextcheck // The independent right endpoint cancellation terminates the relay.
		cancel(context.Cause(right.Context()))
	})
	defer stopRight()

	transfer := func(
		src DatagramConnection,
		dst DatagramConnection,
		leftToRight bool,
	) {
		var stats DatagramTransfer

		defer func() {
			results <- datagramTransferResult{
				leftToRight: leftToRight,
				transfer:    stats,
			}
		}()

		for {
			if ctx.Err() != nil {
				return
			}

			payload, err := src.Read()
			if err != nil {
				if ctx.Err() != nil {
					return
				}

				if src.Context().Err() != nil {
					cancel(context.Cause(src.Context())) //nolint:contextcheck // Propagate the independent source endpoint cancellation cause.
					return
				}

				var netErr net.Error

				if errors.As(err, &netErr) && netErr.Timeout() {
					// Prevent busy loops when an endpoint
					// repeatedly returns immediate timeouts.
					timer := time.NewTimer(datagramTimeoutBackoff)

					select {
					case <-ctx.Done():
						timer.Stop()
						return

					case <-timer.C:
						timer.Stop()
					}

					continue
				}

				cancel(fmt.Errorf("datagram read: %w", err))
				return
			}

			if ctx.Err() != nil {
				return
			}

			if err := dst.Write(payload); err != nil {
				cancel(fmt.Errorf("datagram write: %w", err))
				return
			}

			stats.Datagrams++
			stats.Bytes += uint64(len(payload))

			// Empty datagrams also count as successful activity.
			tracker.touch()
		}
	}

	go transfer(left, right, true)
	go transfer(right, left, false)

	<-ctx.Done()

	cause := context.Cause(ctx)

	// Closing both endpoints interrupts pending reads and writes.
	leftErr := left.Close()
	rightErr := right.Close()

	// Collect both transfer results before returning.
	for range 2 {
		completed := <-results

		if completed.leftToRight {
			result.LeftToRight = completed.transfer
		} else {
			result.RightToLeft = completed.transfer
		}
	}

	<-watcherDone

	return result, errors.Join(cause, leftErr, rightErr)
}
