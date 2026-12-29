package guest

import (
	"context"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

const guestServiceControllerCleanOutput = "LoadState=loaded\n" +
	"ActiveState=inactive\n" +
	"SubState=dead\n" +
	"Result=success\n"

type guestServiceControllerTestProcess struct {
	result process.ExitResult
	err    error
	waits  int
	kills  int
}

func (owned *guestServiceControllerTestProcess) Wait(
	context.Context,
) (process.ExitResult, error) {
	owned.waits++

	return owned.result, owned.err
}

func (owned *guestServiceControllerTestProcess) Kill() error {
	owned.kills++

	return nil
}

func newGuestServiceControllerTestProcess() *guestServiceControllerTestProcess {
	return &guestServiceControllerTestProcess{
		result: process.ExitResult{
			Code:       0,
			Successful: true,
		},
	}
}

func guestServiceControllerTestExecutables() guestServiceExecutables {
	return guestServiceExecutables{
		sudo:      "/usr/bin/sudo",
		systemctl: "/usr/bin/systemctl",
	}
}

func newGuestServiceControllerTestStreams(
	t *testing.T,
) guestServiceCommandStreams {
	t.Helper()

	directory := t.TempDir()

	open := func(name string) *os.File {
		t.Helper()

		file, err := os.CreateTemp(directory, name+"-*")
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			if err := file.Close(); err != nil {
				t.Error(err)
			}
		})

		return file
	}

	return guestServiceCommandStreams{
		input:       open("input"),
		output:      open("output"),
		diagnostics: open("diagnostics"),
	}
}

func assertGuestServiceControllerDeadline(
	t *testing.T,
	ctx context.Context,
	maximum time.Duration,
) {
	t.Helper()

	deadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("execution context has no deadline")
	}

	remaining := time.Until(deadline)

	if remaining <= 0 || remaining > maximum {
		t.Fatalf("unexpected execution deadline: %v", remaining)
	}
}

func TestGuestServiceControllerCommands(t *testing.T) {
	executables := guestServiceControllerTestExecutables()

	tests := []struct {
		name        string
		operation   guestServiceOperation
		arguments   []string
		timeout     time.Duration
		interactive bool
	}{
		{
			name:        "authorize",
			operation:   guestServiceAuthorize,
			arguments:   []string{"-v"},
			timeout:     120 * time.Second,
			interactive: true,
		},
		{
			name:      "start",
			operation: guestServiceStart,
			arguments: []string{
				"-n",
				executables.systemctl,
				"start",
				"hyperv-connect.service",
			},
			timeout: 30 * time.Second,
		},
		{
			name:      "stop",
			operation: guestServiceStop,
			arguments: []string{
				"-n",
				executables.systemctl,
				"stop",
				"hyperv-connect.service",
			},
			timeout: 30 * time.Second,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			streams := newGuestServiceControllerTestStreams(t)
			owned := newGuestServiceControllerTestProcess()
			starts := 0

			state, err := runGuestServiceCommandWith(
				t.Context(),
				test.operation,
				executables,
				streams,
				func(
					ctx context.Context,
					spec process.StreamSpec,
				) (guestServiceProcess, error) {
					starts++

					assertGuestServiceControllerDeadline(
						t, ctx, test.timeout,
					)

					if spec.Executable != executables.sudo ||
						!reflect.DeepEqual(spec.Arguments, test.arguments) ||
						spec.WorkingDirectory != "/" ||
						spec.WaitDelay != 5*time.Second ||
						spec.Stdout != streams.output ||
						spec.Stderr != streams.diagnostics {
						t.Fatalf("unexpected command streams: %+v", spec)
					}

					if test.interactive {
						if spec.Stdin != streams.input {
							t.Fatal("interactive input not preserved")
						}
					} else if spec.Stdin != nil {
						t.Fatal("noninteractive command inherited input")
					}

					return owned, nil
				},
			)

			if err != nil ||
				state != (guestServiceState{}) ||
				starts != 1 ||
				owned.waits != 1 ||
				owned.kills != 0 {
				t.Fatalf(
					"execution: state=%+v starts=%d waits=%d kills=%d err=%v",
					state, starts, owned.waits, owned.kills, err,
				)
			}

			for _, file := range []*os.File{
				streams.input,
				streams.output,
				streams.diagnostics,
			} {
				if _, err := file.Stat(); err != nil {
					t.Fatalf("borrowed file was closed: %v", err)
				}
			}
		})
	}
}

func TestGuestServiceControllerShow(t *testing.T) {
	streams := newGuestServiceControllerTestStreams(t)
	executables := guestServiceControllerTestExecutables()
	owned := newGuestServiceControllerTestProcess()
	starts := 0

	state, err := runGuestServiceCommandWith(
		t.Context(),
		guestServiceShow,
		executables,
		streams,
		func(
			ctx context.Context,
			spec process.StreamSpec,
		) (guestServiceProcess, error) {
			starts++

			assertGuestServiceControllerDeadline(
				t, ctx, 10*time.Second,
			)

			expectedArguments := []string{
				"show",
				"hyperv-connect.service",
				"-p", "LoadState",
				"-p", "ActiveState",
				"-p", "SubState",
				"-p", "Result",
			}

			if spec.Executable != executables.systemctl ||
				!reflect.DeepEqual(spec.Arguments, expectedArguments) ||
				spec.Stdin != nil ||
				spec.Stderr != streams.diagnostics ||
				spec.WorkingDirectory != "/" ||
				spec.WaitDelay != 5*time.Second {
				t.Fatalf("unexpected state command: %+v", spec)
			}

			if _, ok := spec.Stdout.(*guestServiceStateCapture); !ok {
				t.Fatal("state stdout is not a bounded capture")
			}

			for _, fragment := range []string{
				"LoadState=loaded\n",
				"ActiveState=inactive\n",
				"SubState=dead\n",
				"Result=success\n",
			} {
				n, err := io.WriteString(spec.Stdout, fragment)
				if err != nil || n != len(fragment) {
					t.Fatalf("capture write: n=%d err=%v", n, err)
				}
			}

			if _, err := io.WriteString(
				spec.Stderr, "independent diagnostic\n",
			); err != nil {
				t.Fatal(err)
			}

			return owned, nil
		},
	)

	expected := guestServiceState{
		loadState:   "loaded",
		activeState: "inactive",
		subState:    "dead",
		result:      "success",
	}

	if err != nil ||
		state != expected ||
		starts != 1 ||
		owned.waits != 1 ||
		owned.kills != 0 {
		t.Fatalf("state=%+v starts=%d err=%v", state, starts, err)
	}

	output, err := streams.output.Stat()
	if err != nil || output.Size() != 0 {
		t.Fatalf("state output leaked to operator output: %v", err)
	}

	diagnostics, err := streams.diagnostics.Stat()
	if err != nil || diagnostics.Size() == 0 {
		t.Fatalf("diagnostic output not preserved: %v", err)
	}
}

func TestGuestServiceControllerObservedActiveState(t *testing.T) {
	streams := newGuestServiceControllerTestStreams(t)
	owned := newGuestServiceControllerTestProcess()

	state, err := runGuestServiceCommandWith(
		t.Context(),
		guestServiceShow,
		guestServiceControllerTestExecutables(),
		streams,
		func(
			_ context.Context,
			spec process.StreamSpec,
		) (guestServiceProcess, error) {
			_, err := io.WriteString(
				spec.Stdout,
				"LoadState=loaded\n"+
					"ActiveState=active\n"+
					"SubState=running\n"+
					"Result=success\n",
			)

			return owned, err
		},
	)

	expected := guestServiceState{
		loadState:   "loaded",
		activeState: "active",
		subState:    "running",
		result:      "success",
	}

	if err != nil || state != expected {
		t.Fatalf("active state: %+v err=%v", state, err)
	}
}

func TestGuestServiceControllerInvalidOutput(t *testing.T) {
	tests := []struct {
		name   string
		output string
		cause  error
	}{
		{
			name:   "empty",
			output: "",
			cause:  errGuestServiceStateUnavailable,
		},
		{
			name:   "incomplete",
			output: "LoadState=loaded\n",
			cause:  errGuestServiceStateUnavailable,
		},
		{
			name: "oversized",
			output: guestServiceControllerCleanOutput +
				strings.Repeat("x", guestServiceStateMaxBytes),
			cause: errGuestServiceOutputTooLarge,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			owned := newGuestServiceControllerTestProcess()
			starts := 0

			state, err := runGuestServiceCommandWith(
				t.Context(),
				guestServiceShow,
				guestServiceControllerTestExecutables(),
				newGuestServiceControllerTestStreams(t),
				func(
					_ context.Context,
					spec process.StreamSpec,
				) (guestServiceProcess, error) {
					starts++

					n, err := io.WriteString(spec.Stdout, test.output)
					if err != nil || n != len(test.output) {
						t.Fatalf("capture write: n=%d err=%v", n, err)
					}

					return owned, nil
				},
			)

			if state != (guestServiceState{}) ||
				!errors.Is(err, errGuestServiceCommandExecution) ||
				!errors.Is(err, test.cause) ||
				starts != 1 ||
				owned.waits != 1 ||
				owned.kills != 0 {
				t.Fatalf("invalid observation: state=%+v err=%v", state, err)
			}
		})
	}
}

func TestGuestServiceControllerFailedExit(t *testing.T) {
	owned := &guestServiceControllerTestProcess{
		result: process.ExitResult{
			Code:       1,
			Successful: false,
		},
	}

	state, err := runGuestServiceCommandWith(
		t.Context(),
		guestServiceShow,
		guestServiceControllerTestExecutables(),
		newGuestServiceControllerTestStreams(t),
		func(
			_ context.Context,
			spec process.StreamSpec,
		) (guestServiceProcess, error) {
			_, err := io.WriteString(
				spec.Stdout,
				guestServiceControllerCleanOutput,
			)

			return owned, err
		},
	)

	if state != (guestServiceState{}) ||
		!errors.Is(err, errGuestServiceCommandExecution) ||
		!errors.Is(err, errGuestServiceProcessFailed) ||
		owned.waits != 1 ||
		owned.kills != 0 {
		t.Fatalf("failed exit: state=%+v err=%v", state, err)
	}
}

func TestGuestServiceControllerAcquisitionFailure(t *testing.T) {
	failure := errors.New("injected command acquisition failure")

	state, err := runGuestServiceCommandWith(
		t.Context(),
		guestServiceStart,
		guestServiceControllerTestExecutables(),
		newGuestServiceControllerTestStreams(t),
		func(
			context.Context,
			process.StreamSpec,
		) (guestServiceProcess, error) {
			return nil, failure
		},
	)

	if state != (guestServiceState{}) ||
		!errors.Is(err, errGuestServiceCommandExecution) ||
		!errors.Is(err, errGuestServiceProcessFailed) ||
		!errors.Is(err, failure) {
		t.Fatalf("acquisition failure: state=%+v err=%v", state, err)
	}
}

func TestGuestServiceControllerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	owned := newGuestServiceControllerTestProcess()

	state, err := runGuestServiceCommandWith(
		ctx,
		guestServiceShow,
		guestServiceControllerTestExecutables(),
		newGuestServiceControllerTestStreams(t),
		func(
			context.Context,
			process.StreamSpec,
		) (guestServiceProcess, error) {
			cancel()

			return owned, nil
		},
	)

	if state != (guestServiceState{}) ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, errGuestServiceCommandExecution) ||
		owned.kills != 1 ||
		owned.waits != 1 {
		t.Fatalf(
			"cancellation: state=%+v kills=%d waits=%d err=%v",
			state, owned.kills, owned.waits, err,
		)
	}
}

func TestGuestServiceControllerCancelledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	state, err := runGuestServiceCommandWith(
		ctx,
		guestServiceStart,
		guestServiceControllerTestExecutables(),
		newGuestServiceControllerTestStreams(t),
		func(
			context.Context,
			process.StreamSpec,
		) (guestServiceProcess, error) {
			t.Fatal("command acquired after cancellation")

			return nil, nil
		},
	)

	if state != (guestServiceState{}) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled execution: state=%+v err=%v", state, err)
	}
}

func TestGuestServiceControllerInvalidCommand(t *testing.T) {
	state, err := runGuestServiceCommandWith(
		t.Context(),
		guestServiceStart,
		guestServiceExecutables{},
		newGuestServiceControllerTestStreams(t),
		func(
			context.Context,
			process.StreamSpec,
		) (guestServiceProcess, error) {
			t.Fatal("invalid command was acquired")

			return nil, nil
		},
	)

	if state != (guestServiceState{}) ||
		!errors.Is(err, errGuestServiceCommandExecution) ||
		!errors.Is(err, errInvalidGuestServiceCommand) {
		t.Fatalf("invalid command: state=%+v err=%v", state, err)
	}
}

func TestGuestServiceControllerInvalidDependencies(t *testing.T) {
	streams := newGuestServiceControllerTestStreams(t)
	executables := guestServiceControllerTestExecutables()

	start := func(
		context.Context,
		process.StreamSpec,
	) (guestServiceProcess, error) {
		t.Fatal("command acquired with invalid dependencies")

		return nil, nil
	}

	missingInput := streams
	missingInput.input = nil

	missingOutput := streams
	missingOutput.output = nil

	missingDiagnostics := streams
	missingDiagnostics.diagnostics = nil

	tests := []struct {
		name      string
		ctx       context.Context
		operation guestServiceOperation
		streams   guestServiceCommandStreams
		start     guestServiceCommandStart
	}{
		{
			name:      "nil context",
			operation: guestServiceShow,
			streams:   streams,
			start:     start,
		},
		{
			name:      "nil acquisition",
			ctx:       t.Context(),
			operation: guestServiceShow,
			streams:   streams,
		},
		{
			name:      "missing interactive input",
			ctx:       t.Context(),
			operation: guestServiceAuthorize,
			streams:   missingInput,
			start:     start,
		},
		{
			name:      "missing output",
			ctx:       t.Context(),
			operation: guestServiceStart,
			streams:   missingOutput,
			start:     start,
		},
		{
			name:      "missing diagnostics",
			ctx:       t.Context(),
			operation: guestServiceShow,
			streams:   missingDiagnostics,
			start:     start,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state, err := runGuestServiceCommandWith(
				test.ctx,
				test.operation,
				executables,
				test.streams,
				test.start,
			)

			if state != (guestServiceState{}) ||
				!errors.Is(err, errGuestServiceCommandExecution) {
				t.Fatalf("invalid dependencies: state=%+v err=%v", state, err)
			}
		})
	}
}
