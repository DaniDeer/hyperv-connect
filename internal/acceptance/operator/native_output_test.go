package operator

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

const nativeOutputTestLine = "HVC1 SHUTDOWN-AUTHORIZED " +
	"0123456789abcdef0123456789abcdef\n"

func TestNativeOutputValid(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	calls := 0

	output := newNativeLineOutput(func(data []byte) (int, error) {
		calls++

		if string(data) != nativeOutputTestLine {
			t.Fatalf("unexpected output: %q", data)
		}

		return len(data), nil
	})

	err := output(ctx, nil, nativeOutputTestLine)

	if err != nil || calls != 1 {
		t.Fatalf("native output = %v, calls=%d", err, calls)
	}
}

func TestNativeOutputPartialWrites(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	var published strings.Builder

	calls := 0

	output := newNativeLineOutput(func(data []byte) (int, error) {
		calls++

		count := min(7, len(data))

		return published.Write(data[:count])
	})

	err := output(ctx, nil, nativeOutputTestLine)

	if err != nil ||
		published.String() != nativeOutputTestLine ||
		calls < 2 {
		t.Fatalf(
			"partial output = %q, %v, calls=%d",
			published.String(),
			err,
			calls,
		)
	}
}

func TestNativeOutputPending(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	calls := 0

	output := newNativeLineOutput(func(data []byte) (int, error) {
		calls++

		if calls < 3 {
			return 0, nil
		}

		return len(data), nil
	})

	err := output(ctx, nil, nativeOutputTestLine)

	if err != nil || calls != 3 {
		t.Fatalf("pending output = %v, calls=%d", err, calls)
	}
}

func TestNativeOutputInvalidLine(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	calls := 0

	output := newNativeLineOutput(func(data []byte) (int, error) {
		calls++
		return len(data), nil
	})

	lines := []string{
		"",
		"\n",
		"HVC1 invalid\n",
		strings.TrimSuffix(nativeOutputTestLine, "\n"),
		strings.ReplaceAll(nativeOutputTestLine, "\n", "\r\n"),
		nativeOutputTestLine + nativeOutputTestLine,
		" " + nativeOutputTestLine,
		nativeOutputTestLine + "\x00",
		strings.Repeat("x", 257) + "\n",
	}

	for index, line := range lines {
		err := output(ctx, nil, line)

		if !errors.Is(err, ErrInvalidReceiptLine) {
			t.Fatalf("invalid line %d: %v", index, err)
		}
	}

	if calls != 0 {
		t.Fatalf("invalid lines reached native output: %d", calls)
	}
}

func TestNativeOutputInvalidOperation(t *testing.T) {
	output := newNativeLineOutput(func(data []byte) (int, error) {
		t.Fatal("unbounded output operation executed")

		return len(data), nil
	})

	err := output(t.Context(), nil, nativeOutputTestLine)

	if !errors.Is(err, ErrInvalidOperation) {
		t.Fatalf("unbounded output error = %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	output = newNativeLineOutput(nil)

	err = output(ctx, nil, nativeOutputTestLine)

	if !errors.Is(err, ErrInvalidOperation) {
		t.Fatalf("missing output attempt error = %v", err)
	}
}

func TestNativeOutputInvalidWriteCount(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	for _, count := range []int{
		-1,
		len(nativeOutputTestLine) + 1,
	} {
		calls := 0

		output := newNativeLineOutput(func([]byte) (int, error) {
			calls++
			return count, nil
		})

		err := output(ctx, nil, nativeOutputTestLine)

		if !errors.Is(err, ErrReceiptOutput) || calls != 1 {
			t.Fatalf(
				"invalid count %d: %v, calls=%d",
				count,
				err,
				calls,
			)
		}
	}
}

func TestNativeOutputWriteFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	calls := 0

	output := newNativeLineOutput(func([]byte) (int, error) {
		calls++
		return 3, io.ErrClosedPipe
	})

	err := output(ctx, nil, nativeOutputTestLine)

	if !errors.Is(err, io.ErrClosedPipe) || calls != 1 {
		t.Fatalf("partial output failure = %v, calls=%d", err, calls)
	}
}

func TestNativeOutputCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	cancel()

	calls := 0

	output := newNativeLineOutput(func(data []byte) (int, error) {
		calls++
		return len(data), nil
	})

	err := output(ctx, nil, nativeOutputTestLine)

	if !errors.Is(err, context.Canceled) || calls != 0 {
		t.Fatalf("cancelled output = %v, calls=%d", err, calls)
	}
}

func TestNativeOutputCancellationDuringWrite(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	output := newNativeLineOutput(func(data []byte) (int, error) {
		cancel()
		return len(data), nil
	})

	err := output(ctx, nil, nativeOutputTestLine)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled completed write = %v", err)
	}
}

func TestNativeOutputDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		3*nativeInputPollInterval,
	)
	defer cancel()

	calls := 0

	output := newNativeLineOutput(func([]byte) (int, error) {
		calls++
		return 0, nil
	})

	err := output(ctx, nil, nativeOutputTestLine)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("output deadline = %v", err)
	}

	if calls == 0 || calls > 4 {
		t.Fatalf("unexpected output polling count: %d", calls)
	}
}

func TestNativeOutputProcessExited(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	done := make(chan struct{})
	close(done)

	calls := 0

	output := newNativeLineOutput(func(data []byte) (int, error) {
		calls++
		return len(data), nil
	})

	err := output(ctx, done, nativeOutputTestLine)

	if !errors.Is(err, ErrObservedProcessExited) || calls != 0 {
		t.Fatalf("exited process output = %v, calls=%d", err, calls)
	}
}

func TestNativeOutputProcessExitDuringWrite(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	done := make(chan struct{})

	output := newNativeLineOutput(func(data []byte) (int, error) {
		close(done)
		return len(data), nil
	})

	err := output(ctx, done, nativeOutputTestLine)

	if !errors.Is(err, ErrObservedProcessExited) {
		t.Fatalf("process exit during output = %v", err)
	}
}

func TestNativeOutputProcessExitWhilePending(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	done := make(chan struct{})

	output := newNativeLineOutput(func([]byte) (int, error) {
		close(done)
		return 0, nil
	})

	err := output(ctx, done, nativeOutputTestLine)

	if !errors.Is(err, ErrObservedProcessExited) {
		t.Fatalf("pending output process exit = %v", err)
	}
}

func TestNativeOutputInvalidDestination(t *testing.T) {
	output, err := NewNativeOutput(nil)

	if output != nil ||
		!errors.Is(err, ErrNativeOutputUnavailable) {
		t.Fatalf("nil output destination = %v", err)
	}

	file, err := os.CreateTemp(t.TempDir(), "operator-output-*")
	if err != nil {
		t.Fatal(err)
	}

	output, destinationErr := NewNativeOutput(file)

	if output != nil ||
		!errors.Is(destinationErr, ErrNativeOutputUnavailable) {
		t.Errorf("regular output destination = %v", destinationErr)
	}

	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	output, err = NewNativeOutput(file)

	if output != nil ||
		!errors.Is(err, ErrNativeOutputUnavailable) {
		t.Fatalf("closed output destination = %v", err)
	}
}
