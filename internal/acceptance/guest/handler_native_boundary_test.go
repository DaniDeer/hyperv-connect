package guest

import (
	"context"
	"errors"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestGuestNativeHandlerBoundaryExpiredDeadline(t *testing.T) {
	f := newGuestNativeHandlerShutdownFixture(t)

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	result, err := f.run(ctx)

	if !errors.Is(err, context.DeadlineExceeded) ||
		result != (guestShutdownResult{}) ||
		len(f.events) != 0 {
		t.Fatalf("expired shutdown executed operations: %v", err)
	}
}

func TestGuestNativeHandlerBoundaryInstructionCancellation(t *testing.T) {
	f := newGuestNativeHandlerShutdownFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	result, err := runGuestHandlerShutdownWith(
		ctx,
		networkprobe.ExternalProbeSettings{},
		f.operations(),
		func(
			execution context.Context,
			done <-chan struct{},
			line string,
		) error {
			if err := f.instruction(execution, done, line); err != nil {
				return err
			}

			cancel()

			return f.failure
		},
		f.authorize,
		f.complete,
		f.coordinate,
	)

	if !errors.Is(err, context.Canceled) ||
		!errors.Is(err, f.failure) ||
		result != (guestShutdownResult{}) {
		t.Fatalf("combined instruction failure lost: %v", err)
	}

	f.expectEvents("instruction")
}

func TestGuestNativeHandlerBoundaryInstructionDeadline(t *testing.T) {
	f := newGuestNativeHandlerShutdownFixture(t)

	ctx, cancel := context.WithTimeout(
		t.Context(),
		time.Second,
	)
	defer cancel()

	parentDeadline, _ := ctx.Deadline()

	result, err := runGuestHandlerShutdownWith(
		ctx,
		networkprobe.ExternalProbeSettings{},
		f.operations(),
		func(
			execution context.Context,
			done <-chan struct{},
			line string,
		) error {
			deadline, ok := execution.Deadline()

			if !ok || !deadline.Equal(parentDeadline) {
				t.Fatal("instruction extended parent deadline")
			}

			return f.instruction(execution, done, line)
		},
		f.authorize,
		f.complete,
		f.coordinate,
	)

	if err != nil || result.completion != f.completion {
		t.Fatalf("parent deadline binding failed: %v", err)
	}
}

func TestGuestNativeHandlerBoundaryAuthorizationCancellation(t *testing.T) {
	f := newGuestNativeHandlerShutdownFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	result, err := runGuestHandlerShutdownWith(
		ctx,
		networkprobe.ExternalProbeSettings{},
		f.operations(),
		f.instruction,
		func(execution context.Context) error {
			if err := f.authorize(execution); err != nil {
				return err
			}

			cancel()

			return nil
		},
		f.complete,
		f.coordinate,
	)

	if !errors.Is(err, context.Canceled) ||
		result != (guestShutdownResult{}) {
		t.Fatalf("authorization cancellation lost: %v", err)
	}

	f.expectEvents(
		"instruction",
		"read",
		"open",
		"write-ready",
		"instruction",
		"read",
		"authorize",
	)
}

func TestGuestNativeHandlerBoundaryEvidenceCancellation(t *testing.T) {
	f := newGuestNativeHandlerShutdownFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	result, err := runGuestHandlerShutdownWith(
		ctx,
		networkprobe.ExternalProbeSettings{},
		f.operations(),
		f.instruction,
		f.authorize,
		func(
			execution context.Context,
			value receipt.Receipt,
		) error {
			if err := f.complete(execution, value); err != nil {
				return err
			}

			cancel()

			return nil
		},
		f.coordinate,
	)

	if !errors.Is(err, context.Canceled) ||
		result != (guestShutdownResult{}) {
		t.Fatalf("completion cancellation lost: %v", err)
	}

	f.expectEvents(
		"instruction",
		"read",
		"open",
		"write-ready",
		"instruction",
		"read",
		"authorize",
		"stop",
		"evidence",
	)

	if len(f.written) != 1 || f.written[0] != f.ready {
		t.Fatal("cancelled completion changed canonical output")
	}
}

func TestGuestNativeHandlerBoundaryUnexpectedRead(t *testing.T) {
	f := newGuestNativeHandlerShutdownFixture(t)

	result, err := runGuestHandlerShutdownWith(
		t.Context(),
		networkprobe.ExternalProbeSettings{},
		f.operations(),
		f.instruction,
		f.authorize,
		f.complete,
		func(
			ctx context.Context,
			_ networkprobe.ExternalProbeSettings,
			ops guestShutdownOperations,
		) (guestShutdownResult, error) {
			for range 3 {
				if _, err := ops.read(ctx); err != nil {
					return guestShutdownResult{}, err
				}
			}

			return guestShutdownResult{}, nil
		},
	)

	if !errors.Is(err, errGuestHandler) ||
		result != (guestShutdownResult{}) {
		t.Fatalf("unexpected receipt read accepted: %v", err)
	}

	f.expectEvents(
		"instruction",
		"read",
		"instruction",
		"read",
	)
}

func TestGuestNativeHandlerBoundaryInvalidReceiptOutput(t *testing.T) {
	f := newGuestNativeHandlerShutdownFixture(t)

	for _, value := range []receipt.Receipt{
		{},
		{
			Kind:  receipt.ShutdownAuthorized,
			RunID: f.completion.RunID,
		},
	} {
		write := bindGuestHandlerShutdownWrite(
			f.operations().write,
			f.complete,
		)

		if err := write(t.Context(), value); !errors.Is(
			err,
			receipt.ErrInvalidReceipt,
		) {
			t.Fatalf("unexpected receipt accepted: %v", err)
		}
	}

	if len(f.events) != 0 || len(f.written) != 0 {
		t.Fatal("invalid receipt reached publication")
	}
}

func TestGuestNativeHandlerBoundaryNativeExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	err := Run(
		ctx,
		profile.ModeStandard,
		profile.GuestProfile{},
		os.Stdin,
		os.Stdout,
		os.Stderr,
	)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("native deadline lost: %v", err)
	}
}

func TestGuestNativeHandlerBoundaryNativeInvalidMode(t *testing.T) {
	var invalid profile.Mode

	err := Run(
		t.Context(),
		invalid,
		profile.GuestProfile{},
		os.Stdin,
		os.Stdout,
		os.Stderr,
	)

	if !errors.Is(err, errInvalidGuestHandler) {
		t.Fatalf("invalid native mode accepted: %v", err)
	}
}

func openGuestNativeHandlerTestPipe(
	t *testing.T,
) (*os.File, *os.File) {
	t.Helper()

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = reader.Close()
		_ = writer.Close()
	})

	return reader, writer
}

func readGuestNativeHandlerTestPipe(
	t *testing.T,
	reader *os.File,
	writer *os.File,
) string {
	t.Helper()

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func TestGuestNativeHandlerBoundaryNativeOutputIsolation(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native Linux pipe output qualification")
	}

	f := newGuestNativeHandlerShutdownFixture(t)

	receiptReader, receiptWriter := openGuestNativeHandlerTestPipe(t)
	diagnosticReader, diagnosticWriter := openGuestNativeHandlerTestPipe(t)

	output, err := operator.NewNativeOutput(receiptWriter)
	if err != nil {
		t.Fatal(err)
	}

	instruct, err := operator.NewNativeInstructionOutput(
		diagnosticWriter,
	)
	if err != nil {
		t.Fatal(err)
	}

	ops := f.operations()

	ops.write = func(
		ctx context.Context,
		value receipt.Receipt,
	) error {
		return operator.WriteReceipt(
			ctx,
			nil,
			output,
			value,
		)
	}

	ctx, cancel := context.WithTimeout(
		t.Context(),
		5*time.Second,
	)
	defer cancel()

	result, err := runGuestHandlerShutdownWith(
		ctx,
		networkprobe.ExternalProbeSettings{},
		ops,
		instruct,
		f.authorize,
		f.complete,
		f.coordinate,
	)

	if err != nil || result.completion != f.completion {
		t.Fatalf("native output binding failed: %v", err)
	}

	wire := readGuestNativeHandlerTestPipe(
		t,
		receiptReader,
		receiptWriter,
	)

	diagnostics := readGuestNativeHandlerTestPipe(
		t,
		diagnosticReader,
		diagnosticWriter,
	)

	ready, err := receipt.Encode(f.ready)
	if err != nil {
		t.Fatal(err)
	}

	completion, err := receipt.Encode(f.completion)
	if err != nil {
		t.Fatal(err)
	}

	if wire != ready+"\n"+completion+"\n" {
		t.Fatalf("unexpected canonical wire output: %q", wire)
	}

	if !strings.Contains(
		diagnostics,
		string(receipt.ShutdownAuthorized),
	) ||
		!strings.Contains(
			diagnostics,
			string(receipt.HostStopped),
		) {
		t.Fatalf("missing diagnostic instructions: %q", diagnostics)
	}

	if strings.Contains(diagnostics, completion+"\n") {
		t.Fatal("canonical receipt leaked into diagnostics")
	}

	if !containsGuestHandlerTestEvent(f.events, "evidence") {
		t.Fatal("native publication omitted completion evidence")
	}

	t.Log("Native diagnostic and canonical receipt streams remained isolated")
}

func TestGuestNativeHandlerBoundaryCleanupAdapters(t *testing.T) {
	ctx := t.Context()

	var recovery *guestRecoveryHold
	var shutdown *guestShutdownHold

	if err := closeNativeGuestHandlerRecovery(
		ctx,
		recovery,
	); err == nil {
		t.Fatal("invalid recovery hold unexpectedly closed")
	}

	if err := closeNativeGuestHandlerShutdown(
		ctx,
		shutdown,
	); err == nil {
		t.Fatal("invalid shutdown hold unexpectedly closed")
	}

	var missingService *guestServiceLifecycle

	if err := closeNativeGuestHandlerService(
		ctx,
		missingService,
	); err == nil {
		t.Fatal("invalid service unexpectedly closed")
	}

	executed := false

	service := &guestServiceLifecycle{
		execute: func(
			_ context.Context,
			_ guestServiceOperation,
		) (guestServiceState, error) {
			executed = true

			return guestServiceState{}, nil
		},
	}

	if err := closeNativeGuestHandlerService(
		ctx,
		service,
	); err != nil {
		t.Fatal(err)
	}

	if !service.closed || executed {
		t.Fatal("service cleanup adapter changed ownership semantics")
	}

	t.Log("Cleanup adapters preserve native resource ownership semantics")
}
