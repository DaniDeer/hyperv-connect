package main

import (
	"context"
	"log/slog"
	"sync"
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
) (context.Context, func()) {
	runtimeContext, cancel := context.WithCancel(
		context.WithoutCancel(parent),
	)

	done := make(chan struct{})

	stop := context.AfterFunc(parent, func() {
		defer close(done)

		logger.Info("host.shutdown.requested")

		cancel()
		closeListener()
	})

	var releaseOnce sync.Once

	release := func() {
		releaseOnce.Do(func() {
			if !stop() {
				<-done
			}

			cancel()
		})
	}

	return runtimeContext, release
}
