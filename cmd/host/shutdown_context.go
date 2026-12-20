package main

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

var errHostShutdownRequestTimeout = errors.New(
	"host shutdown request logging timed out",
)

// newHostShutdownContext separates the host shutdown signal from
// runtime cancellation to establish deterministic event ordering.
//
// The caller must release the context after runtime cleanup.
// Repeated and concurrent release calls are safe.
func newHostShutdownContext(
	parent context.Context,
	logger *slog.Logger,
	closeListener func(),
	requestTimeout time.Duration,
) (context.Context, func()) {
	runtimeContext, cancel := context.WithCancelCause(
		context.WithoutCancel(parent),
	)

	done := make(chan struct{})

	stop := context.AfterFunc(parent, func() {
		defer close(done)

		fallbackDone := make(chan struct{})

		timer := time.AfterFunc(requestTimeout, func() {
			defer close(fallbackDone)

			cancel(errHostShutdownRequestTimeout)
			closeListener()
		})

		logger.Info("host.shutdown.requested")

		if timer.Stop() {
			cancel(nil)
			closeListener()
		} else {
			<-fallbackDone
		}
	})

	var releaseOnce sync.Once

	release := func() {
		releaseOnce.Do(func() {
			if !stop() {
				<-done
			}

			cancel(nil)
		})
	}

	return runtimeContext, release
}

// watchHostShutdown bounds process termination after an
// operator shutdown signal, including blocked logging.
func watchHostShutdown(
	ctx context.Context,
	deadline time.Duration,
	onTimeout func(),
) func() {
	finished := make(chan struct{})

	stop := context.AfterFunc(ctx, func() {
		timer := time.NewTimer(deadline)
		defer timer.Stop()

		select {
		case <-finished:
		case <-timer.C:
			select {
			case <-finished:
			default:
				onTimeout()
			}
		}
	})

	return func() {
		close(finished)
		stop()
	}
}
