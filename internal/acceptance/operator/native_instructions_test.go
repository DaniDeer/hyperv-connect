package operator

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestNativeInstructionOutputValid(t *testing.T) {
	for _, line := range []string{
		"Start guest acceptance now.\n",
		"Paste the complete guest receipt here.\n",
		strings.Repeat("x", receipt.MaxLineBytes) + "\n",
	} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)

		var published []byte

		output := newNativeInstructionOutput(
			func(data []byte) (int, error) {
				count := min(len(data), 3)
				published = append(published, data[:count]...)
				return count, nil
			},
		)

		err := output(ctx, nil, line)
		cancel()

		if err != nil || string(published) != line {
			t.Fatalf("instruction publication: bytes=%d err=%v",
				len(published), err)
		}
	}
}

func TestNativeInstructionOutputInvalid(t *testing.T) {
	for _, line := range []string{
		"",
		"\n",
		" \n",
		"missing newline",
		"embedded\nnewline\n",
		"carriage return\r\n",
		"tab\tcharacter\n",
		"null\x00character\n",
		"non-ASCII \u00e4\n",
		strings.Repeat("x", receipt.MaxLineBytes+1) + "\n",
		"HVC1 SHUTDOWN-AUTHORIZED 0123456789abcdef0123456789abcdef\n",
		"HVC1 invalid receipt\n",
	} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)

		calls := 0

		output := newNativeInstructionOutput(
			func(data []byte) (int, error) {
				calls++
				return len(data), nil
			},
		)

		err := output(ctx, nil, line)
		cancel()

		if !errors.Is(err, ErrInvalidInstructionLine) || calls != 0 {
			t.Fatalf("invalid instruction %q: calls=%d err=%v",
				line, calls, err)
		}
	}
}

func TestNativeInstructionOutputCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	cancel()

	output := newNativeInstructionOutput(
		func([]byte) (int, error) {
			t.Fatal("cancelled instruction performed native write")
			return 0, nil
		},
	)

	if err := output(ctx, nil, "Start guest.\n"); !errors.Is(
		err, context.Canceled,
	) {
		t.Fatalf("cancelled instruction: %v", err)
	}
}

func TestNativeInstructionOutputProcessExit(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	done := make(chan struct{})
	close(done)

	output := newNativeInstructionOutput(
		func([]byte) (int, error) {
			t.Fatal("instruction written after process exit")
			return 0, nil
		},
	)

	if err := output(ctx, done, "Start guest.\n"); !errors.Is(
		err, ErrObservedProcessExited,
	) {
		t.Fatalf("exited process: %v", err)
	}
}

func TestNativeInstructionOutputWriteFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	expected := errors.New("native instruction write failed")

	output := newNativeInstructionOutput(
		func([]byte) (int, error) {
			return 0, expected
		},
	)

	if err := output(ctx, nil, "Start guest.\n"); !errors.Is(err, expected) {
		t.Fatalf("instruction write failure: %v", err)
	}
}

func TestNativeInstructionOutputMissingDeadline(t *testing.T) {
	output := newNativeInstructionOutput(
		func([]byte) (int, error) {
			t.Fatal("unbounded instruction performed native write")
			return 0, nil
		},
	)

	if err := output(t.Context(), nil, "Start guest.\n"); !errors.Is(
		err, ErrInvalidOperation,
	) {
		t.Fatalf("unbounded instruction: %v", err)
	}
}

func TestNativeInstructionOutputMissingFile(t *testing.T) {
	output, err := NewNativeInstructionOutput(nil)

	if output != nil || !errors.Is(err, ErrNativeOutputUnavailable) {
		t.Fatalf("missing instruction file: %v", err)
	}
}

func TestNativeInstructionOutputReceiptIsolation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	output := newNativeLineOutput(
		func([]byte) (int, error) {
			t.Fatal("receipt channel published operator instructions")
			return 0, nil
		},
	)

	if err := output(ctx, nil, "Start guest.\n"); !errors.Is(
		err, ErrInvalidReceiptLine,
	) {
		t.Fatalf("receipt channel isolation: %v", err)
	}
}
