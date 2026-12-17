package observability

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

const periodicCollectionTimeout = 2 * time.Second

// RunPeriodicSnapshots emits local diagnostic snapshots
// at the configured interval until the context is cancelled.
//
// This method is synchronous. The caller owns the worker
// lifecycle and must wait for termination before shutting
// down the telemetry provider.
func (l *Local) RunPeriodicSnapshots(
	ctx context.Context,
	interval time.Duration,
) error {
	if interval <= 0 {
		return fmt.Errorf(
			"periodic snapshot interval must be positive",
		)
	}

	if ctx.Err() != nil {
		return nil
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil

		case <-ticker.C:
			if ctx.Err() != nil {
				return nil
			}

			collectionCtx, cancel := context.WithTimeout(
				ctx,
				periodicCollectionTimeout,
			)

			err := l.EmitSnapshot(
				collectionCtx,
				SnapshotPeriodic,
			)

			cancel()

			if ctx.Err() != nil {
				return nil
			}

			if err != nil {
				// Do not expose arbitrary SDK errors or
				// diagnostic input through the logging sink.
				l.telemetry.Logger().LogAttrs(
					ctx,
					slog.LevelWarn,
					"metrics.collection.failed",
					slog.String(
						"component",
						"observability",
					),
					slog.String(
						"trigger",
						"periodic",
					),
				)
			}
		}
	}
}
