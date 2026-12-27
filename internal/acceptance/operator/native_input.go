package operator

import (
	"context"
	"errors"
	"os"
	"time"
)

const nativeInputPollInterval = 25 * time.Millisecond

// ErrNativeInputUnavailable identifies an unsupported or unavailable
// native operator input source.
var ErrNativeInputUnavailable = errors.New(
	"acceptance operator: native input unavailable",
)

// nativeByteAttempt represents a nonblocking, single-byte observation.
//
// A false availability result indicates that no byte is currently
// available. An error terminates the observation.
type nativeByteAttempt func() (byte, bool, error)

// NewNativeInput creates an input adapter for a supported native source.
//
// The caller retains ownership of the supplied file and must ensure
// exclusive, sequential access throughout the adapter lifetime.
//
// The adapter must not close the supplied file or abandon blocked
// background operations.
func NewNativeInput(file *os.File) (ByteInput, error) {
	if file == nil {
		return nil, ErrNativeInputUnavailable
	}

	attempt, err := newPlatformInputAttempt(file)
	if err != nil {
		return nil, ErrNativeInputUnavailable
	}

	return newNativeByteInput(attempt), nil
}

// newNativeByteInput combines nonblocking observations with bounded
// context and process-aware waiting.
func newNativeByteInput(attempt nativeByteAttempt) ByteInput {
	return func(
		ctx context.Context,
		processDone <-chan struct{},
	) (byte, error) {
		if !boundedOperatorContext(ctx) || attempt == nil {
			return 0, ErrInvalidOperation
		}

		for {
			if err := operatorStatus(ctx, processDone); err != nil {
				return 0, err
			}

			value, available, attemptErr := attempt()

			if err := operatorStatus(ctx, processDone); err != nil {
				return 0, err
			}

			if attemptErr != nil {
				return 0, attemptErr
			}

			if available {
				return value, nil
			}

			if err := waitNativeInput(ctx, processDone); err != nil {
				return 0, err
			}
		}
	}
}

// waitNativeInput bounds the interval between native input observations.
func waitNativeInput(
	ctx context.Context,
	processDone <-chan struct{},
) error {
	timer := time.NewTimer(nativeInputPollInterval)
	defer timer.Stop()

	select {
	case <-ctx.Done():
	case <-processDone:
	case <-timer.C:
	}

	return operatorStatus(ctx, processDone)
}
