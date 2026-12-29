package guest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/shutdown"
)

var errGuestShutdownCoordinationTestFailure = errors.New(
	"shutdown coordination test operation failed",
)

type guestShutdownCoordinationTestFixture struct {
	flow *guestShutdownHoldTestFixture

	authorization receipt.Receipt
	stopped       receipt.Receipt
	published     []receipt.Receipt

	reads int
	stops int

	failAt         string
	waitForFailure bool
}

func newGuestShutdownCoordinationTestFixture() *guestShutdownCoordinationTestFixture {
	runID := strings.Repeat("1", 32)

	return &guestShutdownCoordinationTestFixture{
		flow: newGuestShutdownHoldTestFixture(),
		authorization: receipt.Receipt{
			Kind:  receipt.ShutdownAuthorized,
			RunID: runID,
		},
		stopped: receipt.Receipt{
			Kind:          receipt.HostStopped,
			RunID:         runID,
			ConsoleSHA256: strings.Repeat("a", 64),
		},
	}
}

func (f *guestShutdownCoordinationTestFixture) read(
	ctx context.Context,
) (receipt.Receipt, error) {
	f.reads++

	if _, ok := ctx.Deadline(); !ok {
		return receipt.Receipt{}, errGuestShutdownCoordinationTestFailure
	}

	if f.reads == 1 {
		if f.failAt == "authorization" {
			return receipt.Receipt{}, errGuestShutdownCoordinationTestFailure
		}

		return f.authorization, nil
	}

	if f.reads != 2 || f.failAt == "host" {
		return receipt.Receipt{}, errGuestShutdownCoordinationTestFailure
	}

	select {
	case <-f.flow.started:
	case <-ctx.Done():
		return receipt.Receipt{}, ctx.Err()
	}

	close(f.flow.finish)

	if f.waitForFailure {
		<-ctx.Done()

		return receipt.Receipt{}, ctx.Err()
	}

	return f.stopped, nil
}

func (f *guestShutdownCoordinationTestFixture) write(
	ctx context.Context,
	value receipt.Receipt,
) error {
	if _, ok := ctx.Deadline(); !ok {
		return errGuestShutdownCoordinationTestFailure
	}

	if value.Kind == receipt.ShutdownReady && f.failAt == "ready" ||
		value.Kind == receipt.GuestAccepted && f.failAt == "completion" {
		return errGuestShutdownCoordinationTestFailure
	}

	f.published = append(f.published, value)

	return nil
}

func (f *guestShutdownCoordinationTestFixture) open(
	ctx context.Context,
	settings networkprobe.ExternalProbeSettings,
) (*guestShutdownHold, error) {
	return openGuestShutdownHoldWith(
		ctx,
		settings,
		f.flow.acquire,
	)
}

func (f *guestShutdownCoordinationTestFixture) stop(
	_ context.Context,
) error {
	f.stops++

	if f.failAt == "stop" ||
		f.flow.closures != 1 ||
		!f.flow.observed {
		return errGuestShutdownCoordinationTestFailure
	}

	return nil
}

func (f *guestShutdownCoordinationTestFixture) operations() guestShutdownOperations {
	return guestShutdownOperations{
		read:  f.read,
		write: f.write,
		open:  f.open,
		stop:  f.stop,
	}
}

func TestGuestShutdownCoordinationSuccess(t *testing.T) {
	f := newGuestShutdownCoordinationTestFixture()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	result, err := runGuestShutdownWith(ctx, f.flow.settings, f.operations())

	if err != nil || result.pendingHold != nil ||
		f.reads != 2 || f.stops != 1 ||
		f.flow.closures != 1 || len(f.published) != 2 {
		t.Fatalf("shutdown coordination failed: %+v %v", result, err)
	}

	if result.completion != f.published[1] ||
		f.published[0].Counters != f.flow.initial ||
		result.completion.Counters != f.flow.final {
		t.Fatal("incorrect correlated shutdown evidence")
	}

	if err := receipt.ValidateCompletion(
		f.published[0],
		f.stopped,
		result.completion,
	); err != nil {
		t.Fatal(err)
	}
}

func TestGuestShutdownCoordinationStageFailures(t *testing.T) {
	for _, stage := range []string{
		"authorization",
		"ready",
		"host",
		"stop",
		"completion",
	} {
		t.Run(stage, func(t *testing.T) {
			f := newGuestShutdownCoordinationTestFixture()
			f.failAt = stage

			result, err := runGuestShutdownWith(
				t.Context(),
				f.flow.settings,
				f.operations(),
			)

			if !errors.Is(err, errGuestShutdownCoordination) ||
				!errors.Is(err, errGuestShutdownCoordinationTestFailure) ||
				result.completion != (receipt.Receipt{}) ||
				result.pendingHold != nil {
				t.Fatalf("failure not preserved: %+v %v", result, err)
			}

			expectedClosures := 1
			if stage == "authorization" {
				expectedClosures = 0
			}

			if f.flow.closures != expectedClosures {
				t.Fatalf("incorrect cleanup count: %d", f.flow.closures)
			}

			for _, value := range f.published {
				if value.Kind == receipt.GuestAccepted {
					t.Fatal("failed run published successful completion")
				}
			}
		})
	}
}

func TestGuestShutdownCoordinationForeignReceipt(t *testing.T) {
	f := newGuestShutdownCoordinationTestFixture()
	f.stopped.RunID = strings.Repeat("2", 32)

	result, err := runGuestShutdownWith(
		t.Context(),
		f.flow.settings,
		f.operations(),
	)

	if result.completion != (receipt.Receipt{}) ||
		!errors.Is(err, errGuestShutdownCoordination) ||
		!errors.Is(err, shutdown.ErrInvalidReceipt) ||
		f.stops != 0 || f.flow.closures != 1 {
		t.Fatalf("foreign host receipt accepted: %+v %v", result, err)
	}
}

func TestGuestShutdownCoordinationFailedObservation(t *testing.T) {
	f := newGuestShutdownCoordinationTestFixture()
	f.flow.observeErr = errGuestShutdownHoldTestFailure
	f.waitForFailure = true

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	result, err := runGuestShutdownWith(ctx, f.flow.settings, f.operations())

	if result.completion != (receipt.Receipt{}) ||
		!errors.Is(err, errGuestShutdownHoldTestFailure) ||
		!errors.Is(err, errGuestShutdownCoordination) ||
		errors.Is(err, context.DeadlineExceeded) ||
		f.stops != 0 || f.flow.closures != 1 {
		t.Fatalf("observation failure not preserved: %+v %v", result, err)
	}

	t.Log("Observation failure cancelled independent receipt input")
}

func TestGuestShutdownCoordinationCancelled(t *testing.T) {
	f := newGuestShutdownCoordinationTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	result, err := runGuestShutdownWith(ctx, f.flow.settings, f.operations())

	if result.completion != (receipt.Receipt{}) ||
		!errors.Is(err, errGuestShutdownCoordination) ||
		!errors.Is(err, context.Canceled) ||
		f.reads != 0 || f.flow.acquisitions != 0 {
		t.Fatalf("cancelled shutdown executed: %+v %v", result, err)
	}
}

func TestGuestShutdownCoordinationInvalidDependencies(t *testing.T) {
	f := newGuestShutdownCoordinationTestFixture()

	result, err := runGuestShutdownWith(
		t.Context(),
		f.flow.settings,
		guestShutdownOperations{},
	)

	if result.completion != (receipt.Receipt{}) ||
		!errors.Is(err, errInvalidGuestShutdownCoordination) {
		t.Fatalf("invalid operations accepted: %+v %v", result, err)
	}
}

func TestGuestShutdownCoordinationWireBinding(t *testing.T) {
	f := newGuestShutdownCoordinationTestFixture()

	authorization, err := receipt.Encode(f.authorization)
	if err != nil {
		t.Fatal(err)
	}

	stopped, err := receipt.Encode(f.stopped)
	if err != nil {
		t.Fatal(err)
	}

	incoming := authorization + "\n" + stopped + "\n"
	offset := 0

	var outgoing []string

	input := func(
		_ context.Context,
		done <-chan struct{},
	) (byte, error) {
		if done != nil || offset >= len(incoming) {
			return 0, errGuestShutdownCoordinationTestFailure
		}

		value := incoming[offset]
		offset++

		if offset == len(incoming) {
			close(f.flow.finish)
		}

		return value, nil
	}

	output := func(
		_ context.Context,
		done <-chan struct{},
		line string,
	) error {
		if done != nil {
			return errGuestShutdownCoordinationTestFailure
		}

		outgoing = append(outgoing, line)

		return nil
	}

	ops := bindNativeGuestShutdownOperations(input, output, f.stop)
	ops.open = f.open

	result, err := runGuestShutdownWith(
		t.Context(),
		f.flow.settings,
		ops,
	)

	if err != nil || len(outgoing) != 2 ||
		f.flow.closures != 1 || f.stops != 1 {
		t.Fatalf("native receipt binding failed: %+v %v", result, err)
	}

	ready, err := receipt.Parse(strings.TrimSuffix(outgoing[0], "\n"))
	if err != nil {
		t.Fatal(err)
	}

	accepted, err := receipt.Parse(strings.TrimSuffix(outgoing[1], "\n"))
	if err != nil {
		t.Fatal(err)
	}

	if accepted != result.completion ||
		receipt.ValidateCompletion(ready, f.stopped, accepted) != nil {
		t.Fatal("native wire receipts were not correlated")
	}
}

func TestGuestShutdownCoordinationNativeCancelled(t *testing.T) {
	f := newGuestShutdownCoordinationTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	hold, err := openNativeGuestShutdownHold(ctx, f.flow.settings)

	if hold != nil ||
		!errors.Is(err, errGuestShutdownHold) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled native acquisition: %v %v", hold, err)
	}
}

func TestGuestShutdownCoordinationNativeInvalid(t *testing.T) {
	result, err := runNativeGuestShutdown(
		t.Context(),
		nil,
		nil,
		nil,
	)

	if result.completion != (receipt.Receipt{}) ||
		!errors.Is(err, errInvalidGuestShutdownCoordination) {
		t.Fatalf("invalid native preflight accepted: %+v %v", result, err)
	}

	hold, err := openNativeGuestShutdownHold(
		t.Context(),
		networkprobe.ExternalProbeSettings{},
	)

	if hold != nil || !errors.Is(err, errInvalidGuestShutdownHold) {
		t.Fatalf("invalid network settings accepted: %v %v", hold, err)
	}
}

func TestGuestShutdownCoordinationNativeBindNil(t *testing.T) {
	if bindNativeGuestShutdownHeldFlow(nil) != nil {
		t.Fatal("nil native flow produced an owned binding")
	}
}
