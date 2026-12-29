package guest

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

type guestServiceControllerWaitProcess struct {
	wait func(context.Context) (process.ExitResult, error)
}

func (owned *guestServiceControllerWaitProcess) Wait(
	ctx context.Context,
) (process.ExitResult, error) {
	return owned.wait(ctx)
}

func (*guestServiceControllerWaitProcess) Kill() error {
	return nil
}

// State capture must be evaluated after the owned process has
// completed, not immediately after process acquisition.
func TestGuestServiceControllerCaptureAfterWait(t *testing.T) {
	streams := newGuestServiceControllerTestStreams(t)
	waits := 0

	state, err := runGuestServiceCommandWith(
		t.Context(),
		guestServiceShow,
		guestServiceControllerTestExecutables(),
		streams,
		func(
			_ context.Context,
			spec process.StreamSpec,
		) (guestServiceProcess, error) {
			return &guestServiceControllerWaitProcess{
				wait: func(
					context.Context,
				) (process.ExitResult, error) {
					waits++

					n, err := io.WriteString(
						spec.Stdout,
						guestServiceControllerCleanOutput,
					)
					if err != nil ||
						n != len(guestServiceControllerCleanOutput) {
						t.Fatalf("capture write: n=%d err=%v", n, err)
					}

					return process.ExitResult{
						Code:       0,
						Successful: true,
					}, nil
				},
			}, nil
		},
	)

	expected := guestServiceState{
		loadState:   "loaded",
		activeState: "inactive",
		subState:    "dead",
		result:      "success",
	}

	if err != nil || state != expected || waits != 1 {
		t.Fatalf(
			"capture after wait: state=%+v waits=%d err=%v",
			state, waits, err,
		)
	}
}

func TestGuestServiceControllerNoninteractiveWithoutInput(t *testing.T) {
	streams := newGuestServiceControllerTestStreams(t)
	streams.input = nil

	owned := newGuestServiceControllerTestProcess()
	starts := 0

	state, err := runGuestServiceCommandWith(
		t.Context(),
		guestServiceStart,
		guestServiceControllerTestExecutables(),
		streams,
		func(
			_ context.Context,
			spec process.StreamSpec,
		) (guestServiceProcess, error) {
			starts++

			if spec.Stdin != nil {
				t.Fatal("noninteractive command inherited input")
			}

			return owned, nil
		},
	)

	if err != nil ||
		state != (guestServiceState{}) ||
		starts != 1 ||
		owned.waits != 1 {
		t.Fatalf("noninteractive execution: state=%+v err=%v", state, err)
	}
}

func newGuestServiceControllerClosedFile(t *testing.T) *os.File {
	t.Helper()

	file, err := os.Create(
		filepath.Join(t.TempDir(), "closed"),
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	return file
}

func TestGuestServiceControllerClosedBorrowedFiles(t *testing.T) {
	streams := newGuestServiceControllerTestStreams(t)
	closed := newGuestServiceControllerClosedFile(t)

	closedInput := streams
	closedInput.input = closed

	closedOutput := streams
	closedOutput.output = closed

	closedDiagnostics := streams
	closedDiagnostics.diagnostics = closed

	tests := []struct {
		name      string
		operation guestServiceOperation
		streams   guestServiceCommandStreams
	}{
		{
			name:      "input",
			operation: guestServiceAuthorize,
			streams:   closedInput,
		},
		{
			name:      "output",
			operation: guestServiceStart,
			streams:   closedOutput,
		},
		{
			name:      "diagnostics",
			operation: guestServiceShow,
			streams:   closedDiagnostics,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state, err := runGuestServiceCommandWith(
				t.Context(),
				test.operation,
				guestServiceControllerTestExecutables(),
				test.streams,
				func(
					context.Context,
					process.StreamSpec,
				) (guestServiceProcess, error) {
					t.Fatal("closed file reached command acquisition")

					return nil, nil
				},
			)

			if state != (guestServiceState{}) ||
				!errors.Is(err, errGuestServiceCommandExecution) ||
				!errors.Is(err, os.ErrClosed) {
				t.Fatalf("closed file: state=%+v err=%v", state, err)
			}
		})
	}
}

func TestGuestServiceControllerUnusedClosedInput(t *testing.T) {
	streams := newGuestServiceControllerTestStreams(t)
	streams.input = newGuestServiceControllerClosedFile(t)

	owned := newGuestServiceControllerTestProcess()

	state, err := runGuestServiceCommandWith(
		t.Context(),
		guestServiceStop,
		guestServiceControllerTestExecutables(),
		streams,
		func(
			_ context.Context,
			spec process.StreamSpec,
		) (guestServiceProcess, error) {
			if spec.Stdin != nil {
				t.Fatal("unused input reached process acquisition")
			}

			return owned, nil
		},
	)

	if err != nil ||
		state != (guestServiceState{}) ||
		owned.waits != 1 {
		t.Fatalf("unused input: state=%+v err=%v", state, err)
	}
}

func TestGuestServiceControllerExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	state, err := runGuestServiceCommandWith(
		ctx,
		guestServiceAuthorize,
		guestServiceControllerTestExecutables(),
		newGuestServiceControllerTestStreams(t),
		func(
			context.Context,
			process.StreamSpec,
		) (guestServiceProcess, error) {
			t.Fatal("expired context reached command acquisition")

			return nil, nil
		},
	)

	if state != (guestServiceState{}) ||
		!errors.Is(err, errGuestServiceCommandExecution) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired execution: state=%+v err=%v", state, err)
	}
}

func TestGuestServiceControllerCancelledWaitWithOutput(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	state, err := runGuestServiceCommandWith(
		ctx,
		guestServiceShow,
		guestServiceControllerTestExecutables(),
		newGuestServiceControllerTestStreams(t),
		func(
			_ context.Context,
			spec process.StreamSpec,
		) (guestServiceProcess, error) {
			return &guestServiceControllerWaitProcess{
				wait: func(
					context.Context,
				) (process.ExitResult, error) {
					_, err := io.WriteString(
						spec.Stdout,
						guestServiceControllerCleanOutput,
					)

					cancel()

					return process.ExitResult{
						Code:       0,
						Successful: true,
					}, err
				},
			}, nil
		},
	)

	if state != (guestServiceState{}) ||
		!errors.Is(err, errGuestServiceCommandExecution) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled observation: state=%+v err=%v", state, err)
	}
}

func TestGuestServiceControllerCombinedAcquisitionFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	failure := errors.New("injected command start failure")
	owned := newGuestServiceControllerTestProcess()

	state, err := runGuestServiceCommandWith(
		ctx,
		guestServiceStart,
		guestServiceControllerTestExecutables(),
		newGuestServiceControllerTestStreams(t),
		func(
			context.Context,
			process.StreamSpec,
		) (guestServiceProcess, error) {
			cancel()

			return owned, failure
		},
	)

	if state != (guestServiceState{}) ||
		!errors.Is(err, errGuestServiceCommandExecution) ||
		!errors.Is(err, errGuestServiceProcessFailed) ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, failure) ||
		owned.kills != 1 ||
		owned.waits != 1 {
		t.Fatalf(
			"combined failure: state=%+v kills=%d waits=%d err=%v",
			state, owned.kills, owned.waits, err,
		)
	}
}
