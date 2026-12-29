package guest

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestGuestNativeHandlerOperationBinding(t *testing.T) {
	ops := nativeGuestHandlerOperations()

	if !ops.valid() {
		t.Fatal("incomplete native handler operation binding")
	}

	bindings := []struct {
		name     string
		actual   any
		expected any
	}{
		{
			"preflight",
			ops.prepare,
			prepareNativeGuestPreflight,
		},
		{
			"initial",
			ops.initial,
			runNativeGuestInitialPhase,
		},
		{
			"recovery hold",
			ops.openRecovery,
			openNativeGuestRecoveryHold,
		},
		{
			"capacity telemetry",
			ops.observeCapacity,
			observeGuestCapacityTelemetry,
		},
		{
			"transport recovery",
			ops.recoverTransport,
			runNativeGuestTransportRecovery,
		},
		{
			"recovered",
			ops.recovered,
			runNativeGuestRecoveredPhase,
		},
		{
			"evidence",
			ops.publish,
			publishGuestEvidence,
		},
		{
			"shutdown",
			ops.shutdown,
			runNativeGuestHandlerShutdown,
		},
		{
			"recovery release",
			ops.closeRecovery,
			closeNativeGuestHandlerRecovery,
		},
		{
			"shutdown release",
			ops.closeShutdown,
			closeNativeGuestHandlerShutdown,
		},
		{
			"service release",
			ops.closeService,
			closeNativeGuestHandlerService,
		},
	}

	for _, binding := range bindings {
		t.Run(binding.name, func(t *testing.T) {
			if reflect.ValueOf(binding.actual).Pointer() !=
				reflect.ValueOf(binding.expected).Pointer() {
				t.Fatal("qualified operation was not directly bound")
			}
		})
	}
}

type guestNativeHandlerShutdownFixture struct {
	t            *testing.T
	events       []string
	instructions []string
	written      []receipt.Receipt
	completion   receipt.Receipt
	ready        receipt.Receipt
	pending      *guestShutdownHold
	failureStage string
	failure      error
}

func newGuestNativeHandlerShutdownFixture(
	t *testing.T,
) *guestNativeHandlerShutdownFixture {
	t.Helper()

	f := newGuestHandlerTestFixture(t, profile.ModeStandard)

	return &guestNativeHandlerShutdownFixture{
		t:          t,
		completion: f.completion,
		ready: receipt.Receipt{
			Kind:     receipt.ShutdownReady,
			RunID:    f.completion.RunID,
			Counters: f.recovered,
		},
		pending: &guestShutdownHold{},
		failure: errors.New("injected native shutdown failure"),
	}
}

func (f *guestNativeHandlerShutdownFixture) stage(
	name string,
) error {
	f.events = append(f.events, name)

	if name == f.failureStage {
		return f.failure
	}

	return nil
}

func (f *guestNativeHandlerShutdownFixture) expectEvents(
	expected ...string,
) {
	f.t.Helper()

	if !reflect.DeepEqual(f.events, expected) {
		f.t.Fatalf(
			"unexpected native sequence:\n got: %v\nwant: %v",
			f.events,
			expected,
		)
	}
}

func (f *guestNativeHandlerShutdownFixture) operations() guestShutdownOperations {
	return guestShutdownOperations{
		read: func(context.Context) (receipt.Receipt, error) {
			return receipt.Receipt{}, f.stage("read")
		},

		write: func(
			_ context.Context,
			value receipt.Receipt,
		) error {
			name := "write-ready"

			if value.Kind == receipt.GuestAccepted {
				name = "write-completion"
			}

			if err := f.stage(name); err != nil {
				return err
			}

			f.written = append(f.written, value)

			return nil
		},

		open: func(
			_ context.Context,
			_ networkprobe.ExternalProbeSettings,
		) (*guestShutdownHold, error) {
			return f.pending, f.stage("open")
		},

		stop: func(context.Context) error {
			return f.stage("stop")
		},
	}
}

func (f *guestNativeHandlerShutdownFixture) instruction(
	ctx context.Context,
	_ <-chan struct{},
	line string,
) error {
	f.t.Helper()

	if ctx.Err() != nil {
		f.t.Fatal("instruction received inactive context")
	}

	if _, ok := ctx.Deadline(); !ok {
		f.t.Fatal("instruction received unbounded context")
	}

	if line == "" {
		f.t.Fatal("missing operator instruction")
	}

	f.instructions = append(f.instructions, line)

	return f.stage("instruction")
}

func (f *guestNativeHandlerShutdownFixture) authorize(
	context.Context,
) error {
	return f.stage("authorize")
}

func (f *guestNativeHandlerShutdownFixture) complete(
	_ context.Context,
	value receipt.Receipt,
) error {
	if value != f.completion {
		f.t.Fatal("completion receipt changed")
	}

	return f.stage("evidence")
}

// coordinate exercises the supplied adapters without acquiring
// actual sockets, terminals, or managed service resources.
func (f *guestNativeHandlerShutdownFixture) coordinate(
	ctx context.Context,
	settings networkprobe.ExternalProbeSettings,
	ops guestShutdownOperations,
) (guestShutdownResult, error) {
	if _, err := ops.read(ctx); err != nil {
		return guestShutdownResult{}, err
	}

	hold, err := ops.open(ctx, settings)
	if err != nil {
		return guestShutdownResult{
			pendingHold: hold,
		}, err
	}

	if err := ops.write(ctx, f.ready); err != nil {
		return guestShutdownResult{
			pendingHold: hold,
		}, err
	}

	if _, err := ops.read(ctx); err != nil {
		return guestShutdownResult{
			pendingHold: hold,
		}, err
	}

	if err := ops.stop(ctx); err != nil {
		return guestShutdownResult{}, err
	}

	if err := ops.write(ctx, f.completion); err != nil {
		return guestShutdownResult{}, err
	}

	return guestShutdownResult{
		completion: f.completion,
	}, nil
}

func (f *guestNativeHandlerShutdownFixture) run(
	ctx context.Context,
) (guestShutdownResult, error) {
	return runGuestHandlerShutdownWith(
		ctx,
		networkprobe.ExternalProbeSettings{},
		f.operations(),
		f.instruction,
		f.authorize,
		f.complete,
		f.coordinate,
	)
}

func TestGuestNativeHandlerShutdownSequence(t *testing.T) {
	f := newGuestNativeHandlerShutdownFixture(t)

	result, err := f.run(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if result.completion != f.completion ||
		result.pendingHold != nil {
		t.Fatalf("unexpected shutdown result: %+v", result)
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
		"write-completion",
	)

	if !reflect.DeepEqual(
		f.written,
		[]receipt.Receipt{f.ready, f.completion},
	) {
		t.Fatalf("unexpected canonical output: %+v", f.written)
	}

	if len(f.instructions) != 2 ||
		!strings.Contains(
			f.instructions[0],
			string(receipt.ShutdownAuthorized),
		) ||
		!strings.Contains(
			f.instructions[1],
			string(receipt.HostStopped),
		) {
		t.Fatalf("unexpected operator instructions: %v", f.instructions)
	}
}

func TestGuestNativeHandlerShutdownStageFailures(t *testing.T) {
	for _, stage := range []string{
		"instruction",
		"read",
		"open",
		"write-ready",
		"authorize",
		"stop",
		"evidence",
		"write-completion",
	} {
		t.Run(stage, func(t *testing.T) {
			f := newGuestNativeHandlerShutdownFixture(t)

			f.failureStage = stage

			result, err := f.run(t.Context())

			if !errors.Is(err, f.failure) {
				t.Fatalf("shutdown failure lost: %v", err)
			}

			if result.completion != (receipt.Receipt{}) {
				t.Fatal("failed shutdown returned completion")
			}

			for _, value := range f.written {
				if value.Kind == receipt.GuestAccepted {
					t.Fatal("failed shutdown published completion")
				}
			}

			if stage == "authorize" &&
				containsGuestHandlerTestEvent(f.events, "stop") {
				t.Fatal("service stop executed without authorization")
			}

			if stage == "evidence" &&
				containsGuestHandlerTestEvent(
					f.events,
					"write-completion",
				) {
				t.Fatal("completion attempted after evidence failure")
			}
		})
	}
}

func TestGuestNativeHandlerShutdownPendingOwnership(t *testing.T) {
	f := newGuestNativeHandlerShutdownFixture(t)
	f.failureStage = "write-ready"

	result, err := f.run(t.Context())

	if !errors.Is(err, f.failure) {
		t.Fatalf("shutdown failure lost: %v", err)
	}

	if result.pendingHold != f.pending {
		t.Fatal("pending shutdown ownership lost")
	}

	f.expectEvents(
		"instruction",
		"read",
		"open",
		"write-ready",
	)
}

func TestGuestNativeHandlerShutdownCancelled(t *testing.T) {
	f := newGuestNativeHandlerShutdownFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	result, err := f.run(ctx)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("shutdown cancellation lost: %v", err)
	}

	if result != (guestShutdownResult{}) ||
		len(f.events) != 0 {
		t.Fatal("cancelled shutdown executed operations")
	}
}

func TestGuestNativeHandlerShutdownInvalidDependencies(t *testing.T) {
	f := newGuestNativeHandlerShutdownFixture(t)

	var missing operator.InstructionOutput

	result, err := runGuestHandlerShutdownWith(
		t.Context(),
		networkprobe.ExternalProbeSettings{},
		f.operations(),
		missing,
		f.authorize,
		f.complete,
		f.coordinate,
	)

	if !errors.Is(err, errInvalidGuestHandler) ||
		result != (guestShutdownResult{}) ||
		len(f.events) != 0 {
		t.Fatalf("invalid shutdown dependencies accepted: %v", err)
	}
}

func TestGuestNativeHandlerShutdownInvalidPreflight(t *testing.T) {
	f := newGuestNativeHandlerShutdownFixture(t)

	result, err := runNativeGuestHandlerShutdown(
		t.Context(),
		guestNativePreflight{},
		f.complete,
	)

	if !errors.Is(err, errInvalidGuestHandler) ||
		result != (guestShutdownResult{}) ||
		len(f.events) != 0 {
		t.Fatalf("invalid native preflight accepted: %v", err)
	}
}

func TestGuestNativeHandlerRunCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := Run(
		ctx,
		profile.ModeStandard,
		profile.GuestProfile{},
		os.Stdin,
		os.Stdout,
		os.Stderr,
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("native cancellation lost: %v", err)
	}
}

func TestGuestNativeHandlerRunInvalidStreams(t *testing.T) {
	err := Run(
		t.Context(),
		profile.ModeStandard,
		profile.GuestProfile{},
		os.Stdin,
		os.Stdin,
		os.Stderr,
	)

	if !errors.Is(err, errInvalidGuestHandler) {
		t.Fatalf("invalid native streams accepted: %v", err)
	}
}

func TestGuestNativeHandlerRunMissingContext(t *testing.T) {
	var missing context.Context

	err := Run(
		missing,
		profile.ModeStandard,
		profile.GuestProfile{},
		os.Stdin,
		os.Stdout,
		os.Stderr,
	)

	if !errors.Is(err, errInvalidGuestHandler) {
		t.Fatalf("missing context accepted: %v", err)
	}
}

var _ func(
	context.Context,
	profile.Mode,
	profile.GuestProfile,
	*os.File,
	*os.File,
	*os.File,
) error = Run
