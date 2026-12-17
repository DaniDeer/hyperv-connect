package observability

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"
)

// SnapshotTrigger identifies the reason for local collection.
type SnapshotTrigger uint8

const (
	SnapshotPeriodic SnapshotTrigger = iota + 1
	SnapshotShutdown
)

func (t SnapshotTrigger) String() string {
	switch t {
	case SnapshotPeriodic:
		return "periodic"
	case SnapshotShutdown:
		return "shutdown"
	default:
		return "unknown"
	}
}

// EmitSnapshot collects and emits a validated local diagnostic
// snapshot through the configured structured logger.
//
// It does not configure exporters, listeners or periodic workers.
// The caller owns scheduling and collection lifecycle.
func (l *Local) EmitSnapshot(
	ctx context.Context,
	trigger SnapshotTrigger,
) error {
	if trigger != SnapshotPeriodic &&
		trigger != SnapshotShutdown {
		return fmt.Errorf("invalid diagnostic snapshot trigger")
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	logger := l.telemetry.Logger()

	if !logger.Enabled(ctx, slog.LevelInfo) {
		return nil
	}

	data, err := l.Collect(ctx)
	if err != nil {
		return fmt.Errorf(
			"collect diagnostic metrics: %w",
			err,
		)
	}

	encoded, err := EncodeDiagnosticSnapshot(
		data,
		time.Now(),
	)
	if err != nil {
		return fmt.Errorf(
			"prepare diagnostic snapshot: %w",
			err,
		)
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	// RawMessage preserves the validated JSON structure and
	// avoids decoding integer counters into float64 values.
	logger.LogAttrs(
		ctx,
		slog.LevelInfo,
		"metrics.snapshot",
		slog.String("component", "observability"),
		slog.String("trigger", trigger.String()),
		slog.Any("snapshot", json.RawMessage(encoded)),
	)

	return nil
}
