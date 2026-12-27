package evidence

import (
	"context"
	"errors"
	"time"
)

const observationInterval = 500 * time.Millisecond

var (
	ErrInvalidObservation = errors.New(
		"acceptance evidence: invalid observation",
	)
	ErrObservedProcessExited = errors.New(
		"acceptance evidence: observed process exited",
	)
)

// WaitForSnapshot observes evidence until the evaluation succeeds.
//
// The context must provide a deadline. Process ownership remains
// with the caller. Observation never terminates the owned process.
func WaitForSnapshot(
	ctx context.Context,
	processDone <-chan struct{},
	path string,
	evaluate func(Snapshot) (bool, error),
) error {
	return waitForSnapshotWith(
		ctx,
		processDone,
		func() (Snapshot, error) {
			return ReadLiveSnapshot(path)
		},
		evaluate,
		observationInterval,
	)
}

func waitForSnapshotWith(
	ctx context.Context,
	processDone <-chan struct{},
	read func() (Snapshot, error),
	evaluate func(Snapshot) (bool, error),
	interval time.Duration,
) error {
	if ctx == nil ||
		processDone == nil ||
		read == nil ||
		evaluate == nil ||
		interval <= 0 {
		return ErrInvalidObservation
	}

	if _, ok := ctx.Deadline(); !ok {
		return ErrInvalidObservation
	}

	for {
		if err := observationStatus(ctx, processDone); err != nil {
			return err
		}

		snapshot, err := read()
		if err != nil {
			return err
		}

		if err := observationStatus(ctx, processDone); err != nil {
			return err
		}

		ready, err := evaluate(snapshot)
		if err != nil {
			return err
		}

		if err := observationStatus(ctx, processDone); err != nil {
			return err
		}

		if ready {
			return nil
		}

		timer := time.NewTimer(interval)

		select {
		case <-processDone:
		case <-ctx.Done():
		case <-timer.C:
		}

		timer.Stop()
	}
}

func observationStatus(
	ctx context.Context,
	processDone <-chan struct{},
) error {
	select {
	case <-processDone:
		return ErrObservedProcessExited
	default:
	}

	return ctx.Err()
}
