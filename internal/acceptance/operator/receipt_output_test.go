package operator

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestWriteReceiptValid(t *testing.T) {
	ctx := operatorTestContext(t)
	done := make(chan struct{})

	calls := 0

	err := WriteReceipt(
		ctx,
		done,
		func(
			observed context.Context,
			processDone <-chan struct{},
			line string,
		) error {
			calls++

			if observed != ctx || processDone != done {
				t.Fatal("output operation lost cancellation ownership")
			}

			if line != operatorTestReadyLine+"\n" {
				t.Fatalf("unexpected output framing: %q", line)
			}

			return nil
		},
		operatorTestReady(t),
	)

	if err != nil || calls != 1 {
		t.Fatalf("WriteReceipt() = %v, calls=%d", err, calls)
	}
}

func TestWriteReceiptInvalid(t *testing.T) {
	calls := 0

	err := WriteReceipt(
		operatorTestContext(t),
		nil,
		func(context.Context, <-chan struct{}, string) error {
			calls++

			return nil
		},
		receipt.Receipt{},
	)

	if !errors.Is(err, ErrInvalidReceiptLine) || calls != 0 {
		t.Fatalf("invalid receipt output: %v, calls=%d", err, calls)
	}
}

func TestWriteReceiptInvalidOperation(t *testing.T) {
	err := WriteReceipt(
		operatorTestContext(t),
		nil,
		nil,
		operatorTestReady(t),
	)

	if !errors.Is(err, ErrInvalidOperation) {
		t.Fatalf("missing output implementation: %v", err)
	}

	err = WriteReceipt(
		t.Context(),
		nil,
		func(context.Context, <-chan struct{}, string) error {
			t.Fatal("unbounded output operation invoked")

			return nil
		},
		operatorTestReady(t),
	)

	if !errors.Is(err, ErrInvalidOperation) {
		t.Fatalf("unbounded output operation error = %v", err)
	}
}

func TestWriteReceiptOutputFailure(t *testing.T) {
	err := WriteReceipt(
		operatorTestContext(t),
		nil,
		func(context.Context, <-chan struct{}, string) error {
			return errors.New("synthetic output failure")
		},
		operatorTestReady(t),
	)

	if !errors.Is(err, ErrReceiptOutput) {
		t.Fatalf("output failure error = %v", err)
	}
}

func TestWriteReceiptProcessExited(t *testing.T) {
	done := make(chan struct{})
	close(done)

	err := WriteReceipt(
		operatorTestContext(t),
		done,
		func(context.Context, <-chan struct{}, string) error {
			t.Fatal("output invoked after process termination")

			return nil
		},
		operatorTestReady(t),
	)

	if !errors.Is(err, ErrObservedProcessExited) {
		t.Fatalf("exited process output error = %v", err)
	}
}

func TestWriteReceiptCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		5*time.Second,
	)
	cancel()

	err := WriteReceipt(
		ctx,
		nil,
		func(context.Context, <-chan struct{}, string) error {
			t.Fatal("cancelled output operation invoked")

			return nil
		},
		operatorTestReady(t),
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled output error = %v", err)
	}
}

func TestWriteReceiptCancellationDuringOutput(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		5*time.Second,
	)
	defer cancel()

	err := WriteReceipt(
		ctx,
		nil,
		func(context.Context, <-chan struct{}, string) error {
			cancel()

			return nil
		},
		operatorTestReady(t),
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("output cancellation hidden by successful write: %v", err)
	}
}

func TestWriteReceiptDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		25*time.Millisecond,
	)
	defer cancel()

	err := WriteReceipt(
		ctx,
		nil,
		func(ctx context.Context, _ <-chan struct{}, _ string) error {
			<-ctx.Done()

			return ctx.Err()
		},
		operatorTestReady(t),
	)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired output error = %v", err)
	}
}

func TestWriteReceiptProcessExitDuringOutput(t *testing.T) {
	done := make(chan struct{})

	err := WriteReceipt(
		operatorTestContext(t),
		done,
		func(context.Context, <-chan struct{}, string) error {
			close(done)

			return nil
		},
		operatorTestReady(t),
	)

	if !errors.Is(err, ErrObservedProcessExited) {
		t.Fatalf("output succeeded despite process exit: %v", err)
	}
}
