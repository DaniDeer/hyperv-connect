package operator

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNativeOutputPartialPendingProgress(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	var published strings.Builder

	calls := 0

	output := newNativeLineOutput(func(data []byte) (int, error) {
		calls++

		if calls == 1 {
			return published.Write(data[:3])
		}

		if string(data) != nativeOutputTestLine[3:] {
			t.Fatalf("unexpected remaining output: %q", data)
		}

		if calls == 2 {
			return 0, nil
		}

		return published.Write(data)
	})

	err := output(ctx, nil, nativeOutputTestLine)

	if err != nil ||
		calls != 3 ||
		published.String() != nativeOutputTestLine {
		t.Fatalf(
			"partial pending output = %q, %v, calls=%d",
			published.String(),
			err,
			calls,
		)
	}
}

func TestNativeOutputPartialProcessExit(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	done := make(chan struct{})

	var published strings.Builder

	calls := 0

	output := newNativeLineOutput(func(data []byte) (int, error) {
		calls++

		count, err := published.Write(data[:3])
		close(done)

		return count, err
	})

	err := output(ctx, done, nativeOutputTestLine)

	if !errors.Is(err, ErrObservedProcessExited) ||
		calls != 1 ||
		published.String() != nativeOutputTestLine[:3] {
		t.Fatalf(
			"partial output process exit = %q, %v, calls=%d",
			published.String(),
			err,
			calls,
		)
	}
}
