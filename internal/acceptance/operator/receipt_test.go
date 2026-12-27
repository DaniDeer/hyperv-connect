package operator

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

const operatorTestRunID = "0123456789abcdef0123456789abcdef"

const operatorTestReadyLine = "HVC1 SHUTDOWN-READY " +
	operatorTestRunID + " 1 1 29 120"

func operatorTestContext(t *testing.T) context.Context {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	t.Cleanup(cancel)

	return ctx
}

func operatorTestInput(value string) ByteInput {
	reader := strings.NewReader(value)

	return func(
		_ context.Context,
		_ <-chan struct{},
	) (byte, error) {
		return reader.ReadByte()
	}
}

func operatorTestReady(t *testing.T) receipt.Receipt {
	t.Helper()

	value, err := receipt.Parse(operatorTestReadyLine)
	if err != nil {
		t.Fatal(err)
	}

	return value
}

func TestReadReceiptValid(t *testing.T) {
	expected := operatorTestReady(t)

	for _, terminator := range []string{"\n", "\r\n"} {
		got, err := ReadReceipt(
			operatorTestContext(t),
			nil,
			operatorTestInput(operatorTestReadyLine+terminator),
		)

		if err != nil || got != expected {
			t.Fatalf("ReadReceipt() = %+v, %v", got, err)
		}
	}
}

func TestReadReceiptAllKinds(t *testing.T) {
	values := []receipt.Receipt{
		{
			Kind:  receipt.ShutdownAuthorized,
			RunID: operatorTestRunID,
		},
		operatorTestReady(t),
		{
			Kind:          receipt.HostStopped,
			RunID:         operatorTestRunID,
			ConsoleSHA256: strings.Repeat("a", 64),
		},
		{
			Kind:          receipt.GuestAccepted,
			RunID:         operatorTestRunID,
			ConsoleSHA256: strings.Repeat("a", 64),
			Counters: receipt.Counters{
				SentDatagrams:     3,
				ReceivedDatagrams: 3,
				SentBytes:         87,
				ReceivedBytes:     360,
			},
		},
	}

	for _, expected := range values {
		t.Run(string(expected.Kind), func(t *testing.T) {
			line, err := receipt.Encode(expected)
			if err != nil {
				t.Fatal(err)
			}

			got, err := ReadReceipt(
				operatorTestContext(t),
				nil,
				operatorTestInput(line+"\n"),
			)

			if err != nil || got != expected {
				t.Fatalf("ReadReceipt() = %+v, %v", got, err)
			}
		})
	}
}

func TestReadReceiptSuccessiveLines(t *testing.T) {
	second := "HVC1 SHUTDOWN-AUTHORIZED " + operatorTestRunID

	input := operatorTestInput(
		operatorTestReadyLine + "\r\n" + second + "\n",
	)

	ctx := operatorTestContext(t)

	firstReceipt, err := ReadReceipt(ctx, nil, input)
	if err != nil || firstReceipt != operatorTestReady(t) {
		t.Fatalf("first receipt = %+v, %v", firstReceipt, err)
	}

	secondReceipt, err := ReadReceipt(ctx, nil, input)
	if err != nil {
		t.Fatal(err)
	}

	if secondReceipt.Kind != receipt.ShutdownAuthorized ||
		secondReceipt.RunID != operatorTestRunID {
		t.Fatal("first acquisition consumed part of the second receipt")
	}
}

func TestReadReceiptInvalidFraming(t *testing.T) {
	tests := []string{
		"\n",
		"\r\n",
		" " + operatorTestReadyLine + "\n",
		operatorTestReadyLine + " \n",
		operatorTestReadyLine + "\t\n",
		operatorTestReadyLine + "\r\r\n",
		strings.Replace(operatorTestReadyLine, "HVC1", "HV\rC1", 1) + "\n",
		operatorTestReadyLine + "\x00\n",
		operatorTestReadyLine + "\x08\n",
		operatorTestReadyLine + "ä\n",
		strings.Replace(operatorTestReadyLine, " ", "  ", 1) + "\n",
	}

	for _, value := range tests {
		got, err := ReadReceipt(
			operatorTestContext(t),
			nil,
			operatorTestInput(value),
		)

		if !errors.Is(err, ErrInvalidReceiptLine) ||
			got != (receipt.Receipt{}) {
			t.Fatalf("invalid receipt framing accepted: %+v, %v", got, err)
		}
	}
}

func TestReadReceiptSizeBoundary(t *testing.T) {
	for _, terminator := range []string{"\n", "\r\n"} {
		got, err := ReadReceipt(
			operatorTestContext(t),
			nil,
			operatorTestInput(
				strings.Repeat("x", receipt.MaxLineBytes)+terminator,
			),
		)

		// The payload is within the framing limit, but does not
		// constitute a canonical receipt.
		if !errors.Is(err, ErrInvalidReceiptLine) ||
			got != (receipt.Receipt{}) {
			t.Fatalf("exact framing boundary: %+v, %v", got, err)
		}
	}
}

func TestReadReceiptOversized(t *testing.T) {
	cases := []struct {
		name      string
		value     string
		wantReads int
	}{
		{
			"payload_limit",
			strings.Repeat("x", receipt.MaxLineBytes+1000),
			receipt.MaxLineBytes + 1,
		},
		{
			"invalid_crlf_boundary",
			strings.Repeat("x", receipt.MaxLineBytes) + "\rx\n",
			receipt.MaxLineBytes + 2,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := operatorTestInput(tc.value)
			reads := 0

			input := func(
				ctx context.Context,
				done <-chan struct{},
			) (byte, error) {
				reads++

				return source(ctx, done)
			}

			got, err := ReadReceipt(
				operatorTestContext(t),
				nil,
				input,
			)

			if !errors.Is(err, ErrReceiptTooLong) ||
				got != (receipt.Receipt{}) {
				t.Fatalf("oversized input accepted: %+v, %v", got, err)
			}

			if reads != tc.wantReads {
				t.Fatalf("input reads = %d, want %d", reads, tc.wantReads)
			}
		})
	}
}

func TestReadReceiptIncomplete(t *testing.T) {
	for _, input := range []string{
		"",
		"HVC1 ",
		operatorTestReadyLine,
		operatorTestReadyLine + "\r",
	} {
		got, err := ReadReceipt(
			operatorTestContext(t),
			nil,
			operatorTestInput(input),
		)

		if !errors.Is(err, ErrReceiptInput) ||
			got != (receipt.Receipt{}) {
			t.Fatalf("incomplete input accepted: %+v, %v", got, err)
		}
	}
}

func TestReadReceiptInputFailure(t *testing.T) {
	got, err := ReadReceipt(
		operatorTestContext(t),
		nil,
		func(context.Context, <-chan struct{}) (byte, error) {
			return 0, errors.New("synthetic input failure")
		},
	)

	if !errors.Is(err, ErrReceiptInput) ||
		got != (receipt.Receipt{}) {
		t.Fatalf("input failure result = %+v, %v", got, err)
	}
}

func TestReadReceiptInvalidOperation(t *testing.T) {
	got, err := ReadReceipt(
		t.Context(),
		nil,
		operatorTestInput(operatorTestReadyLine+"\n"),
	)

	if !errors.Is(err, ErrInvalidOperation) ||
		got != (receipt.Receipt{}) {
		t.Fatalf("unbounded input operation: %+v, %v", got, err)
	}

	got, err = ReadReceipt(operatorTestContext(t), nil, nil)

	if !errors.Is(err, ErrInvalidOperation) ||
		got != (receipt.Receipt{}) {
		t.Fatalf("missing input operation: %+v, %v", got, err)
	}
}

func TestReadReceiptProcessExited(t *testing.T) {
	done := make(chan struct{})
	close(done)

	calls := 0

	got, err := ReadReceipt(
		operatorTestContext(t),
		done,
		func(context.Context, <-chan struct{}) (byte, error) {
			calls++

			return 0, io.EOF
		},
	)

	if !errors.Is(err, ErrObservedProcessExited) ||
		got != (receipt.Receipt{}) ||
		calls != 0 {
		t.Fatalf("exited process input: %+v, %v, calls=%d", got, err, calls)
	}
}

func TestReadReceiptCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		5*time.Second,
	)
	cancel()

	calls := 0

	got, err := ReadReceipt(
		ctx,
		nil,
		func(context.Context, <-chan struct{}) (byte, error) {
			calls++

			return 0, io.EOF
		},
	)

	if !errors.Is(err, context.Canceled) ||
		got != (receipt.Receipt{}) ||
		calls != 0 {
		t.Fatalf("cancelled input: %+v, %v, calls=%d", got, err, calls)
	}
}

func TestReadReceiptDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		25*time.Millisecond,
	)
	defer cancel()

	got, err := ReadReceipt(
		ctx,
		nil,
		func(ctx context.Context, _ <-chan struct{}) (byte, error) {
			<-ctx.Done()

			return 0, ctx.Err()
		},
	)

	if !errors.Is(err, context.DeadlineExceeded) ||
		got != (receipt.Receipt{}) {
		t.Fatalf("expired input: %+v, %v", got, err)
	}
}

func TestReadReceiptProcessExitDuringInput(t *testing.T) {
	done := make(chan struct{})

	got, err := ReadReceipt(
		operatorTestContext(t),
		done,
		func(
			_ context.Context,
			processDone <-chan struct{},
		) (byte, error) {
			if processDone != done {
				t.Fatal("process completion signal was not preserved")
			}

			close(done)

			return 0, io.EOF
		},
	)

	if !errors.Is(err, ErrObservedProcessExited) ||
		got != (receipt.Receipt{}) {
		t.Fatalf("process exit during input: %+v, %v", got, err)
	}
}

func TestReadReceiptCancellationAtCompletion(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		5*time.Second,
	)
	defer cancel()

	source := operatorTestInput(operatorTestReadyLine + "\n")

	got, err := ReadReceipt(
		ctx,
		nil,
		func(
			ctx context.Context,
			done <-chan struct{},
		) (byte, error) {
			value, err := source(ctx, done)

			if value == '\n' {
				cancel()
			}

			return value, err
		},
	)

	if !errors.Is(err, context.Canceled) ||
		got != (receipt.Receipt{}) {
		t.Fatalf("cancelled receipt completion: %+v, %v", got, err)
	}
}
