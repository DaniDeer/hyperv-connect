package operator

import (
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"
)

func TestNativeInputPollInterval(t *testing.T) {
	if nativeInputPollInterval != 25*time.Millisecond {
		t.Fatal("unexpected native input polling interval")
	}
}

func TestNativeInputPolling(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	calls := 0

	input := newNativeByteInput(func() (byte, bool, error) {
		calls++

		if calls < 3 {
			return 0, false, nil
		}

		return 'H', true, nil
	})

	value, err := input(ctx, nil)

	if err != nil || value != 'H' || calls != 3 {
		t.Fatalf(
			"native input = %q, %v, calls=%d",
			value,
			err,
			calls,
		)
	}
}

func TestNativeInputZeroByte(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	input := newNativeByteInput(func() (byte, bool, error) {
		return 0, true, nil
	})

	value, err := input(ctx, nil)
	if err != nil || value != 0 {
		t.Fatalf("zero-byte input = %d, %v", value, err)
	}
}

func TestNativeInputCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	cancel()

	calls := 0

	input := newNativeByteInput(func() (byte, bool, error) {
		calls++
		return 'H', true, nil
	})

	_, err := input(ctx, nil)

	if !errors.Is(err, context.Canceled) || calls != 0 {
		t.Fatalf("cancelled input = %v, calls=%d", err, calls)
	}
}

func TestNativeInputCancellationDuringObservation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	input := newNativeByteInput(func() (byte, bool, error) {
		cancel()
		return 'H', true, nil
	})

	_, err := input(ctx, nil)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled observation = %v", err)
	}
}

func TestNativeInputDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		3*nativeInputPollInterval,
	)
	defer cancel()

	calls := 0

	input := newNativeByteInput(func() (byte, bool, error) {
		calls++
		return 0, false, nil
	})

	_, err := input(ctx, nil)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired observation = %v", err)
	}

	if calls == 0 || calls > 4 {
		t.Fatalf("unexpected polling count: %d", calls)
	}
}

func TestNativeInputProcessExited(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	done := make(chan struct{})
	close(done)

	calls := 0

	input := newNativeByteInput(func() (byte, bool, error) {
		calls++
		return 'H', true, nil
	})

	_, err := input(ctx, done)

	if !errors.Is(err, ErrObservedProcessExited) || calls != 0 {
		t.Fatalf("exited process input = %v, calls=%d", err, calls)
	}
}

func TestNativeInputProcessExitDuringObservation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	done := make(chan struct{})

	input := newNativeByteInput(func() (byte, bool, error) {
		close(done)
		return 'H', true, nil
	})

	_, err := input(ctx, done)

	if !errors.Is(err, ErrObservedProcessExited) {
		t.Fatalf("process exit during observation = %v", err)
	}
}

func TestNativeInputProcessExitWhilePending(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	done := make(chan struct{})

	input := newNativeByteInput(func() (byte, bool, error) {
		close(done)
		return 0, false, nil
	})

	_, err := input(ctx, done)

	if !errors.Is(err, ErrObservedProcessExited) {
		t.Fatalf("pending observation process exit = %v", err)
	}
}

func TestNativeInputObservationFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	input := newNativeByteInput(func() (byte, bool, error) {
		return 0, false, io.EOF
	})

	_, err := input(ctx, nil)

	if !errors.Is(err, io.EOF) {
		t.Fatalf("native input failure = %v", err)
	}
}

func TestNativeInputInvalidOperation(t *testing.T) {
	t.Run("missing_deadline", func(t *testing.T) {
		input := newNativeByteInput(func() (byte, bool, error) {
			t.Fatal("unbounded input observation executed")

			return 0, false, nil
		})

		_, err := input(t.Context(), nil)

		if !errors.Is(err, ErrInvalidOperation) {
			t.Fatalf("unbounded input error = %v", err)
		}
	})

	t.Run("missing_attempt", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(
			t.Context(),
			time.Second,
		)
		defer cancel()

		input := newNativeByteInput(nil)

		_, err := input(ctx, nil)

		if !errors.Is(err, ErrInvalidOperation) {
			t.Fatalf("missing attempt error = %v", err)
		}
	})
}

func TestNativeInputInvalidSource(t *testing.T) {
	input, err := NewNativeInput(nil)

	if input != nil ||
		!errors.Is(err, ErrNativeInputUnavailable) {
		t.Fatalf("nil source error = %v", err)
	}

	file, err := os.CreateTemp(t.TempDir(), "operator-input-*")
	if err != nil {
		t.Fatal(err)
	}

	input, sourceErr := NewNativeInput(file)

	if input != nil ||
		!errors.Is(sourceErr, ErrNativeInputUnavailable) {
		t.Errorf("regular file source error = %v", sourceErr)
	}

	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	input, err = NewNativeInput(file)

	if input != nil ||
		!errors.Is(err, ErrNativeInputUnavailable) {
		t.Fatalf("closed source error = %v", err)
	}
}
