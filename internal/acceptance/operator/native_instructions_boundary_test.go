package operator

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestNativeInstructionOutputMissingAttempt(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	output := newNativeInstructionOutput(nil)

	if err := output(ctx, nil, "Start guest.\n"); !errors.Is(
		err, ErrInvalidOperation,
	) {
		t.Fatalf("missing native attempt: %v", err)
	}
}

func TestNativeInstructionOutputCancellationDuringWrite(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	calls := 0

	output := newNativeInstructionOutput(
		func(data []byte) (int, error) {
			calls++
			cancel()
			return len(data), nil
		},
	)

	err := output(ctx, nil, "Start guest.\n")

	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("cancellation during write: calls=%d err=%v", calls, err)
	}
}

func TestNativeInstructionOutputExitDuringWrite(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	done := make(chan struct{})
	calls := 0

	output := newNativeInstructionOutput(
		func(data []byte) (int, error) {
			calls++
			close(done)
			return len(data), nil
		},
	)

	err := output(ctx, done, "Start guest.\n")

	if !errors.Is(err, ErrObservedProcessExited) || calls != 1 {
		t.Fatalf("process exit during write: calls=%d err=%v", calls, err)
	}
}

func TestNativeInstructionOutputTemporaryUnavailable(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	calls := 0

	output := newNativeInstructionOutput(
		func(data []byte) (int, error) {
			calls++

			if calls == 1 {
				return 0, nil
			}

			return len(data), nil
		},
	)

	err := output(ctx, nil, "Start guest.\n")

	if err != nil || calls != 2 {
		t.Fatalf("temporary output unavailability: calls=%d err=%v", calls, err)
	}
}
