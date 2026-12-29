package guest

import (
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func guestNativePreflightTestStages() []string {
	return []string{
		"terminal",
		"input",
		"receipt",
		"instructions",
		"report",
		"network",
		"service",
		"create",
	}
}

type guestNativePreflightTestFixture struct {
	t       *testing.T
	base    *guestPreflightTestFixture
	streams guestNativePreflightStreams
}

func newGuestNativePreflightTestFixture(
	t *testing.T,
) *guestNativePreflightTestFixture {
	t.Helper()

	pipe := func() (*os.File, *os.File) {
		t.Helper()

		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			if err := errors.Join(reader.Close(), writer.Close()); err != nil {
				t.Error(err)
			}
		})

		return reader, writer
	}

	input, _ := pipe()
	_, output := pipe()
	_, diagnostics := pipe()

	return &guestNativePreflightTestFixture{
		t:    t,
		base: newGuestPreflightTestFixture(t),
		streams: guestNativePreflightStreams{
			input:       input,
			output:      output,
			diagnostics: diagnostics,
		},
	}
}

func (f *guestNativePreflightTestFixture) operations() guestNativePreflightOperations {
	previous := f.base.operations()

	return guestNativePreflightOperations{
		validateTerminal: func(
			_ context.Context,
			input *os.File,
		) error {
			if input != f.streams.input {
				f.t.Fatal("terminal validation received foreign input")
			}

			return f.base.step("terminal")
		},
		bindInput: func(input *os.File) (operator.ByteInput, error) {
			if input != f.streams.input {
				f.t.Fatal("input binding received foreign stream")
			}

			if err := f.base.step("input"); err != nil {
				return nil, err
			}

			return guestOperatorTerminalTestBinding(f.t), nil
		},
		bindReceipt: func(
			output *os.File,
		) (operator.LineOutput, error) {
			if output != f.streams.output {
				f.t.Fatal("receipt binding received foreign stream")
			}

			if err := f.base.step("receipt"); err != nil {
				return nil, err
			}

			return func(context.Context, <-chan struct{}, string) error {
				f.t.Fatal("preflight published an operator receipt")
				return nil
			}, nil
		},
		bindInstruction: func(
			diagnostics *os.File,
		) (operator.InstructionOutput, error) {
			if diagnostics != f.streams.diagnostics {
				f.t.Fatal("instruction binding received foreign stream")
			}

			if err := f.base.step("instructions"); err != nil {
				return nil, err
			}

			return func(context.Context, <-chan struct{}, string) error {
				f.t.Fatal("preflight published an operator instruction")
				return nil
			}, nil
		},
		validateReport:  previous.validateReport,
		validateNetwork: previous.validateNetwork,
		prepareService: func(
			ctx context.Context,
			streams guestServiceCommandStreams,
		) (*guestServiceLifecycle, error) {
			if streams.input != f.streams.input ||
				streams.output != f.streams.diagnostics ||
				streams.diagnostics != f.streams.diagnostics {
				f.t.Fatal("service commands received incorrect streams")
			}

			if streams.output == f.streams.output {
				f.t.Fatal("service command received canonical receipt output")
			}

			return previous.prepareService(ctx)
		},
		createReport: previous.createReport,
	}
}

func (f *guestNativePreflightTestFixture) verifyBorrowedStreams() {
	f.t.Helper()

	for _, stream := range []*os.File{
		f.streams.input,
		f.streams.output,
		f.streams.diagnostics,
	} {
		if _, err := stream.Stat(); err != nil {
			f.t.Fatalf("borrowed stream closed: %v", err)
		}
	}
}

func guestNativePreflightNoAdapters(
	result guestNativePreflight,
) bool {
	return result.readByte == nil &&
		result.writeReceipt == nil &&
		result.writeInstruction == nil
}

func TestGuestNativePreflightValid(t *testing.T) {
	f := newGuestNativePreflightTestFixture(t)

	result, err := prepareNativeGuestPreflightWith(
		t.Context(),
		profile.ModeCapacity,
		f.base.settings,
		f.streams,
		f.operations(),
	)

	if err != nil {
		t.Fatalf("native preflight rejected: %v", err)
	}

	if result.prepared.service != f.base.service ||
		result.prepared.reportDirectory != f.base.settings.ReportDirectory ||
		result.prepared.mode != profile.ModeCapacity ||
		result.readByte == nil ||
		result.writeReceipt == nil ||
		result.writeInstruction == nil {
		t.Fatalf("incomplete native preflight result: %+v", result.prepared)
	}

	if !slices.Equal(f.base.calls, guestNativePreflightTestStages()) {
		t.Fatalf("unexpected native preparation sequence: %v", f.base.calls)
	}

	if result.prepared.service.owned ||
		result.prepared.service.closed {
		t.Fatal("invalid prepared service ownership")
	}

	if err := result.prepared.service.Close(t.Context()); err != nil {
		t.Fatal(err)
	}

	f.verifyBorrowedStreams()
}

func TestGuestNativePreflightStageFailures(t *testing.T) {
	stages := guestNativePreflightTestStages()

	for index, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			f := newGuestNativePreflightTestFixture(t)
			f.base.failAt = stage

			result, err := prepareNativeGuestPreflightWith(
				t.Context(),
				profile.ModeStandard,
				f.base.settings,
				f.streams,
				f.operations(),
			)

			if result.prepared != (guestPreflight{}) ||
				!guestNativePreflightNoAdapters(result) ||
				!errors.Is(err, errGuestPreflight) ||
				!errors.Is(err, f.base.failure) {
				t.Fatalf("native stage failure: %+v %v", result.prepared, err)
			}

			if !slices.Equal(f.base.calls, stages[:index+1]) {
				t.Fatalf("operation continued after failure: %v", f.base.calls)
			}

			if f.base.service.closed != (stage == "create") ||
				f.base.service.owned {
				t.Fatal("incorrect native preparation cleanup")
			}

			f.verifyBorrowedStreams()
		})
	}
}

func TestGuestNativePreflightStageCancellation(t *testing.T) {
	stages := guestNativePreflightTestStages()

	for index, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			f := newGuestNativePreflightTestFixture(t)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			f.base.cancelAt = stage
			f.base.cancel = cancel

			result, err := prepareNativeGuestPreflightWith(
				ctx,
				profile.ModeStandard,
				f.base.settings,
				f.streams,
				f.operations(),
			)

			expected := guestPreflight{}
			if stage == "create" {
				expected.reportDirectory = f.base.settings.ReportDirectory
			}

			if result.prepared != expected ||
				!guestNativePreflightNoAdapters(result) ||
				!errors.Is(err, errGuestPreflight) ||
				!errors.Is(err, context.Canceled) {
				t.Fatalf("native stage cancellation: %+v %v", result.prepared, err)
			}

			if !slices.Equal(f.base.calls, stages[:index+1]) {
				t.Fatalf("operation continued after cancellation: %v", f.base.calls)
			}

			if f.base.service.closed != (stage == "service" || stage == "create") ||
				f.base.service.owned {
				t.Fatal("incorrect native cancellation cleanup")
			}

			f.verifyBorrowedStreams()
		})
	}
}

func TestGuestNativePreflightMissingAdapters(t *testing.T) {
	for _, test := range []struct {
		stage string
		count int
	}{
		{"input", 2},
		{"receipt", 3},
		{"instructions", 4},
	} {
		t.Run(test.stage, func(t *testing.T) {
			f := newGuestNativePreflightTestFixture(t)
			ops := f.operations()

			switch test.stage {
			case "input":
				ops.bindInput = func(*os.File) (operator.ByteInput, error) {
					f.base.calls = append(f.base.calls, "input")
					return nil, nil
				}

			case "receipt":
				ops.bindReceipt = func(*os.File) (operator.LineOutput, error) {
					f.base.calls = append(f.base.calls, "receipt")
					return nil, nil
				}

			case "instructions":
				ops.bindInstruction = func(
					*os.File,
				) (operator.InstructionOutput, error) {
					f.base.calls = append(f.base.calls, "instructions")
					return nil, nil
				}
			}

			result, err := prepareNativeGuestPreflightWith(
				t.Context(),
				profile.ModeStandard,
				f.base.settings,
				f.streams,
				ops,
			)

			expected := operator.ErrNativeOutputUnavailable
			if test.stage == "input" {
				expected = operator.ErrNativeInputUnavailable
			}

			if result.prepared != (guestPreflight{}) ||
				!guestNativePreflightNoAdapters(result) ||
				!errors.Is(err, errGuestPreflight) ||
				!errors.Is(err, expected) {
				t.Fatalf("missing adapter accepted: %+v %v", result.prepared, err)
			}

			if !slices.Equal(
				f.base.calls,
				guestNativePreflightTestStages()[:test.count],
			) {
				t.Fatalf("missing adapter reached subsequent operation: %v", f.base.calls)
			}
		})
	}
}

func TestGuestNativePreflightInvalidStreams(t *testing.T) {
	f := newGuestNativePreflightTestFixture(t)

	for _, streams := range []guestNativePreflightStreams{
		{},
		{nil, f.streams.output, f.streams.diagnostics},
		{f.streams.input, nil, f.streams.diagnostics},
		{f.streams.input, f.streams.output, nil},
		{f.streams.input, f.streams.input, f.streams.diagnostics},
		{f.streams.input, f.streams.output, f.streams.input},
		{f.streams.input, f.streams.output, f.streams.output},
	} {
		result, err := prepareNativeGuestPreflightWith(
			t.Context(),
			profile.ModeStandard,
			f.base.settings,
			streams,
			f.operations(),
		)

		if result.prepared != (guestPreflight{}) ||
			!guestNativePreflightNoAdapters(result) ||
			!errors.Is(err, errGuestPreflight) ||
			len(f.base.calls) != 0 {
			t.Fatalf("invalid stream configuration accepted: %v", err)
		}
	}

	f.verifyBorrowedStreams()
}

func TestGuestNativePreflightInvalidDependencies(t *testing.T) {
	f := newGuestNativePreflightTestFixture(t)

	var missing context.Context

	for _, test := range []struct {
		ctx context.Context
		ops guestNativePreflightOperations
	}{
		{missing, f.operations()},
		{t.Context(), guestNativePreflightOperations{}},
	} {
		result, err := prepareNativeGuestPreflightWith(
			test.ctx,
			profile.ModeStandard,
			f.base.settings,
			f.streams,
			test.ops,
		)

		if result.prepared != (guestPreflight{}) ||
			!guestNativePreflightNoAdapters(result) ||
			!errors.Is(err, errGuestPreflight) ||
			len(f.base.calls) != 0 {
			t.Fatalf("invalid dependencies accepted: %v", err)
		}
	}
}

func TestGuestNativePreflightInvalidSettings(t *testing.T) {
	f := newGuestNativePreflightTestFixture(t)

	var invalidMode profile.Mode

	result, err := prepareNativeGuestPreflightWith(
		t.Context(),
		invalidMode,
		f.base.settings,
		f.streams,
		f.operations(),
	)

	if result.prepared != (guestPreflight{}) ||
		!guestNativePreflightNoAdapters(result) ||
		!errors.Is(err, errGuestPreflight) ||
		len(f.base.calls) != 0 {
		t.Fatalf("invalid native preflight mode accepted: %v", err)
	}
}

func TestGuestNativePreflightCancelledBeforeStart(t *testing.T) {
	f := newGuestNativePreflightTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	result, err := prepareNativeGuestPreflightWith(
		ctx,
		profile.ModeStandard,
		f.base.settings,
		f.streams,
		f.operations(),
	)

	if result.prepared != (guestPreflight{}) ||
		!guestNativePreflightNoAdapters(result) ||
		!errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, context.Canceled) ||
		len(f.base.calls) != 0 {
		t.Fatalf("initial native cancellation: %v", err)
	}
}

func TestGuestNativePreflightNativeCancelled(t *testing.T) {
	f := newGuestNativePreflightTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	result, err := prepareNativeGuestPreflight(
		ctx,
		profile.ModeStandard,
		f.base.settings,
		f.streams,
	)

	if result.prepared != (guestPreflight{}) ||
		!guestNativePreflightNoAdapters(result) ||
		!errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("native wrapper cancellation: %v", err)
	}
}

func TestGuestNativePreflightNativePipe(t *testing.T) {
	f := newGuestNativePreflightTestFixture(t)

	result, err := prepareNativeGuestPreflight(
		t.Context(),
		profile.ModeStandard,
		f.base.settings,
		f.streams,
	)

	if result.prepared != (guestPreflight{}) ||
		!guestNativePreflightNoAdapters(result) ||
		!errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, errGuestOperatorTerminal) {
		t.Fatalf("non-interactive native input classification: %v", err)
	}

	f.verifyBorrowedStreams()
}

func TestGuestNativePreflightNativeBindings(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native Linux terminal binding regression")
	}

	f := newGuestNativePreflightTestFixture(t)

	terminal, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := terminal.Close(); err != nil {
			t.Error(err)
		}
	})

	f.streams.input = terminal

	ops := f.operations()
	ops.validateTerminal = validateGuestOperatorTerminal
	ops.bindInput = operator.NewNativeInput
	ops.bindReceipt = operator.NewNativeOutput
	ops.bindInstruction = operator.NewNativeInstructionOutput
	ops.validateReport = validateGuestReportDirectory
	ops.createReport = createGuestReportDirectory

	// Network and service preparation remain independently controlled.
	// No privileged commands execute in this fixture.
	result, err := prepareNativeGuestPreflightWith(
		t.Context(),
		profile.ModeStandard,
		f.base.settings,
		f.streams,
		ops,
	)

	if err != nil ||
		result.prepared.service != f.base.service ||
		result.prepared.reportDirectory != f.base.settings.ReportDirectory ||
		result.readByte == nil ||
		result.writeReceipt == nil ||
		result.writeInstruction == nil {
		t.Fatalf("native component binding failed: %+v %v", result.prepared, err)
	}

	info, err := os.Lstat(result.prepared.reportDirectory)
	if err != nil || !info.IsDir() {
		t.Fatalf("native report directory unavailable: %v", err)
	}

	if err := result.prepared.service.Close(t.Context()); err != nil {
		t.Fatal(err)
	}

	f.verifyBorrowedStreams()
}
