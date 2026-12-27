package host

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

func TestHostTerminationTimeoutContract(t *testing.T) {
	if hostControlledExitTimeout != 60*time.Second ||
		hostCleanupGraceTimeout != 10*time.Second ||
		hostCleanupForcedTimeout != 5*time.Second {
		t.Fatal("unexpected host termination timeout contract")
	}
}

func requireHostTerminationDeadline(
	t *testing.T,
	ctx context.Context,
	expected time.Duration,
) {
	t.Helper()

	deadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("termination operation has no deadline")
	}

	remaining := time.Until(deadline)

	if remaining <= 0 ||
		remaining > expected ||
		remaining < expected-2*time.Second {
		t.Fatalf(
			"termination deadline = %s, expected %s",
			remaining,
			expected,
		)
	}

	if ctx.Err() != nil {
		t.Fatalf("termination context already cancelled: %v", ctx.Err())
	}
}

func requireHostTermination(
	t *testing.T,
	operations hostTerminationOperations,
) *hostTermination {
	t.Helper()

	termination, err := newHostTerminationWith(operations)
	if err != nil {
		t.Fatalf("create termination coordinator: %v", err)
	}

	if termination == nil {
		t.Fatal("missing termination coordinator")
	}

	return termination
}

func unexpectedHostTerminationOperation(t *testing.T) func() error {
	t.Helper()

	return func() error {
		t.Fatal("unexpected native termination operation")

		return nil
	}
}

func TestHostTerminationControlledExit(t *testing.T) {
	done := make(chan struct{})
	var calls []string

	expected := process.ExitResult{
		Code:       0,
		Successful: true,
	}

	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done: done,
			interrupt: func() error {
				calls = append(calls, "interrupt")
				return nil
			},
			wait: func(ctx context.Context) (process.ExitResult, error) {
				requireHostTerminationDeadline(
					t,
					ctx,
					hostControlledExitTimeout,
				)

				calls = append(calls, "wait")
				close(done)

				return expected, nil
			},
			kill: unexpectedHostTerminationOperation(t),
		},
	)

	if err := termination.request(t.Context()); err != nil {
		t.Fatal(err)
	}

	result, err := termination.waitForExit(t.Context())

	if err != nil || result != expected {
		t.Fatalf("controlled exit = %+v, %v", result, err)
	}

	if !reflect.DeepEqual(calls, []string{"interrupt", "wait"}) {
		t.Fatalf("termination calls = %v", calls)
	}
}

func TestHostTerminationInvalidOperations(t *testing.T) {
	valid := hostTerminationOperations{
		done:      make(chan struct{}),
		interrupt: func() error { return nil },
		wait: func(context.Context) (process.ExitResult, error) {
			return process.ExitResult{}, nil
		},
		kill: func() error { return nil },
	}

	cases := []hostTerminationOperations{
		{},
		{
			interrupt: valid.interrupt,
			wait:      valid.wait,
			kill:      valid.kill,
		},
		{
			done: valid.done,
			wait: valid.wait,
			kill: valid.kill,
		},
		{
			done:      valid.done,
			interrupt: valid.interrupt,
			kill:      valid.kill,
		},
		{
			done:      valid.done,
			interrupt: valid.interrupt,
			wait:      valid.wait,
		},
	}

	for index, operations := range cases {
		result, err := newHostTerminationWith(operations)

		if result != nil ||
			!errors.Is(err, errHostTerminationUnavailable) {
			t.Fatalf("invalid operations %d: %v", index, err)
		}
	}
}

func TestHostTerminationAlreadyExited(t *testing.T) {
	done := make(chan struct{})
	close(done)

	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done:      done,
			interrupt: unexpectedHostTerminationOperation(t),
			wait: func(context.Context) (process.ExitResult, error) {
				t.Fatal("unexpected process wait")
				return process.ExitResult{}, nil
			},
			kill: unexpectedHostTerminationOperation(t),
		},
	)

	err := termination.request(t.Context())

	if !errors.Is(err, errHostTerminationProcessExited) {
		t.Fatalf("already exited process = %v", err)
	}
}

func TestHostTerminationDuplicateInterrupt(t *testing.T) {
	calls := 0

	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done: make(chan struct{}),
			interrupt: func() error {
				calls++
				return nil
			},
			wait: func(context.Context) (process.ExitResult, error) {
				t.Fatal("unexpected process wait")
				return process.ExitResult{}, nil
			},
			kill: unexpectedHostTerminationOperation(t),
		},
	)

	if err := termination.request(t.Context()); err != nil {
		t.Fatal(err)
	}

	err := termination.request(t.Context())

	if !errors.Is(err, errHostTerminationAlreadyRequested) ||
		calls != 1 {
		t.Fatalf("duplicate interrupt = %v, calls=%d", err, calls)
	}
}

func TestHostTerminationWaitWithoutInterrupt(t *testing.T) {
	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done:      make(chan struct{}),
			interrupt: unexpectedHostTerminationOperation(t),
			wait: func(context.Context) (process.ExitResult, error) {
				t.Fatal("unexpected process wait")
				return process.ExitResult{}, nil
			},
			kill: unexpectedHostTerminationOperation(t),
		},
	)

	_, err := termination.waitForExit(t.Context())

	if !errors.Is(err, errHostTerminationNotRequested) {
		t.Fatalf("wait without interrupt = %v", err)
	}
}

func TestHostTerminationInvalidExit(t *testing.T) {
	cases := []process.ExitResult{
		{Code: 0, Successful: false},
		{Code: 1, Successful: false},
		{Code: 1, Successful: true},
		{Code: -1, Successful: false},
	}

	for _, expected := range cases {
		done := make(chan struct{})

		termination := requireHostTermination(
			t,
			hostTerminationOperations{
				done: done,
				interrupt: func() error {
					return nil
				},
				wait: func(context.Context) (process.ExitResult, error) {
					close(done)
					return expected, nil
				},
				kill: unexpectedHostTerminationOperation(t),
			},
		)

		if err := termination.request(t.Context()); err != nil {
			t.Fatal(err)
		}

		_, err := termination.waitForExit(t.Context())

		if !errors.Is(err, errHostTerminationUnsuccessfulExit) {
			t.Fatalf("invalid exit %+v: %v", expected, err)
		}
	}
}

func TestHostTerminationUnobservedExit(t *testing.T) {
	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done:      make(chan struct{}),
			interrupt: func() error { return nil },
			wait: func(context.Context) (process.ExitResult, error) {
				return process.ExitResult{
					Code:       0,
					Successful: true,
				}, nil
			},
			kill: unexpectedHostTerminationOperation(t),
		},
	)

	if err := termination.request(t.Context()); err != nil {
		t.Fatal(err)
	}

	_, err := termination.waitForExit(t.Context())

	if !errors.Is(err, errHostTerminationUnobservedExit) {
		t.Fatalf("unobserved exit = %v", err)
	}
}

func TestHostTerminationWaitFailure(t *testing.T) {
	done := make(chan struct{})

	failure := errors.New("synthetic process wait failure")

	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done:      done,
			interrupt: func() error { return nil },
			wait: func(context.Context) (process.ExitResult, error) {
				close(done)
				return process.ExitResult{}, failure
			},
			kill: unexpectedHostTerminationOperation(t),
		},
	)

	if err := termination.request(t.Context()); err != nil {
		t.Fatal(err)
	}

	_, err := termination.waitForExit(t.Context())

	if !errors.Is(err, failure) {
		t.Fatalf("process wait failure = %v", err)
	}
}

func TestHostTerminationControlledDeadline(t *testing.T) {
	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done:      make(chan struct{}),
			interrupt: func() error { return nil },
			wait: func(ctx context.Context) (process.ExitResult, error) {
				requireHostTerminationDeadline(
					t,
					ctx,
					hostControlledExitTimeout,
				)

				return process.ExitResult{}, context.DeadlineExceeded
			},
			kill: unexpectedHostTerminationOperation(t),
		},
	)

	if err := termination.request(t.Context()); err != nil {
		t.Fatal(err)
	}

	_, err := termination.waitForExit(t.Context())

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("controlled exit deadline = %v", err)
	}
}

func TestHostTerminationCancellationAtExit(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := make(chan struct{})

	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done:      done,
			interrupt: func() error { return nil },
			wait: func(context.Context) (process.ExitResult, error) {
				cancel()
				close(done)

				return process.ExitResult{
					Code:       0,
					Successful: true,
				}, nil
			},
			kill: unexpectedHostTerminationOperation(t),
		},
	)

	if err := termination.request(ctx); err != nil {
		t.Fatal(err)
	}

	_, err := termination.waitForExit(ctx)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled controlled exit = %v", err)
	}
}

func TestHostTerminationCleanupIndependentContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	done := make(chan struct{})
	var calls []string

	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done: done,
			interrupt: func() error {
				calls = append(calls, "interrupt")
				return nil
			},
			wait: func(ctx context.Context) (process.ExitResult, error) {
				requireHostTerminationDeadline(
					t,
					ctx,
					hostCleanupGraceTimeout,
				)

				calls = append(calls, "wait")
				close(done)

				return process.ExitResult{
					Code:       1,
					Successful: false,
				}, nil
			},
			kill: unexpectedHostTerminationOperation(t),
		},
	)

	primary := termination.request(ctx)

	if !errors.Is(primary, context.Canceled) {
		t.Fatalf("cancelled shutdown request = %v", primary)
	}

	if len(calls) != 0 {
		t.Fatalf("cancelled request performed operations: %v", calls)
	}

	if err := termination.cleanup(); err != nil {
		t.Fatalf("independent cleanup = %v", err)
	}

	if !reflect.DeepEqual(calls, []string{"interrupt", "wait"}) {
		t.Fatalf("cleanup calls = %v", calls)
	}
}

func TestHostTerminationCleanupExistingInterrupt(t *testing.T) {
	done := make(chan struct{})
	calls := 0

	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done: done,
			interrupt: func() error {
				calls++
				return nil
			},
			wait: func(ctx context.Context) (process.ExitResult, error) {
				requireHostTerminationDeadline(
					t,
					ctx,
					hostCleanupGraceTimeout,
				)

				close(done)

				return process.ExitResult{}, nil
			},
			kill: unexpectedHostTerminationOperation(t),
		},
	)

	if err := termination.request(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err := termination.cleanup(); err != nil {
		t.Fatal(err)
	}

	if calls != 1 {
		t.Fatalf("cleanup duplicated cooperative interrupt: %d", calls)
	}
}

func TestHostTerminationCleanupFailedInterrupt(t *testing.T) {
	done := make(chan struct{})
	calls := 0

	failure := errors.New("synthetic interrupt failure")

	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done: done,
			interrupt: func() error {
				calls++
				return failure
			},
			wait: func(context.Context) (process.ExitResult, error) {
				close(done)
				return process.ExitResult{}, nil
			},
			kill: unexpectedHostTerminationOperation(t),
		},
	)

	primary := termination.request(t.Context())

	if !errors.Is(primary, failure) {
		t.Fatalf("interrupt failure = %v", primary)
	}

	if err := termination.cleanup(); err != nil {
		t.Fatalf("cleanup after failed interrupt = %v", err)
	}

	if calls != 1 {
		t.Fatalf("cleanup repeated failed interrupt: %d", calls)
	}
}

func TestHostTerminationCleanupAlreadyExited(t *testing.T) {
	done := make(chan struct{})
	close(done)

	waits := 0

	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done:      done,
			interrupt: unexpectedHostTerminationOperation(t),
			wait: func(context.Context) (process.ExitResult, error) {
				waits++
				return process.ExitResult{}, nil
			},
			kill: unexpectedHostTerminationOperation(t),
		},
	)

	if err := termination.cleanup(); err != nil || waits != 1 {
		t.Fatalf("completed process cleanup = %v, waits=%d", err, waits)
	}
}

func TestHostTerminationCleanupEscalation(t *testing.T) {
	done := make(chan struct{})
	var calls []string

	waits := 0

	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done: done,
			interrupt: func() error {
				calls = append(calls, "interrupt")
				return nil
			},
			wait: func(ctx context.Context) (process.ExitResult, error) {
				waits++
				calls = append(calls, "wait")

				switch waits {
				case 1:
					requireHostTerminationDeadline(
						t,
						ctx,
						hostCleanupGraceTimeout,
					)

					return process.ExitResult{}, context.DeadlineExceeded

				case 2:
					requireHostTerminationDeadline(
						t,
						ctx,
						hostCleanupForcedTimeout,
					)

					close(done)

					return process.ExitResult{
						Code:       -1,
						Successful: false,
					}, nil

				default:
					t.Fatal("unexpected cleanup wait")

					return process.ExitResult{}, nil
				}
			},
			kill: func() error {
				calls = append(calls, "kill")
				return nil
			},
		},
	)

	if err := termination.cleanup(); err != nil {
		t.Fatalf("forced cleanup = %v", err)
	}

	expected := []string{"interrupt", "wait", "kill", "wait"}

	if !reflect.DeepEqual(calls, expected) {
		t.Fatalf("cleanup escalation calls = %v", calls)
	}
}

func TestHostTerminationCleanupFailures(t *testing.T) {
	interruptFailure := errors.New("synthetic cleanup interrupt failure")
	killFailure := errors.New("synthetic cleanup kill failure")

	var calls []string

	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done: make(chan struct{}),
			interrupt: func() error {
				calls = append(calls, "interrupt")
				return interruptFailure
			},
			wait: func(context.Context) (process.ExitResult, error) {
				calls = append(calls, "wait")

				return process.ExitResult{}, context.DeadlineExceeded
			},
			kill: func() error {
				calls = append(calls, "kill")
				return killFailure
			},
		},
	)

	err := termination.cleanup()

	for _, expected := range []error{
		interruptFailure,
		killFailure,
		errHostCleanupIncomplete,
		context.DeadlineExceeded,
	} {
		if !errors.Is(err, expected) {
			t.Errorf("cleanup error does not preserve %v: %v", expected, err)
		}
	}

	expected := []string{"interrupt", "wait", "kill", "wait"}

	if !reflect.DeepEqual(calls, expected) {
		t.Fatalf("failed cleanup calls = %v", calls)
	}
}

func TestHostTerminationCleanupCloseFailure(t *testing.T) {
	done := make(chan struct{})
	close(done)

	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done:      done,
			interrupt: unexpectedHostTerminationOperation(t),
			wait: func(context.Context) (process.ExitResult, error) {
				return process.ExitResult{},
					errConsoleEvidenceCloseFailure
			},
			kill: unexpectedHostTerminationOperation(t),
		},
	)

	err := termination.cleanup()

	if !errors.Is(err, errConsoleEvidenceCloseFailure) {
		t.Fatalf("cleanup console close failure = %v", err)
	}
}

func TestHostTerminationOwnedProcessCleanup(t *testing.T) {
	directory := t.TempDir()

	console, err := os.CreateTemp(directory, "console-*")
	if err != nil {
		t.Fatal(err)
	}

	ownedProcess, err := launchTestProcess(
		t,
		process.Spec{
			WorkingDirectory: directory,
			Output:           console,
		},
		"--host-launch-success",
	)

	if err != nil {
		_ = console.Close()
		t.Fatal(err)
	}

	owned := &hostProcess{
		process: ownedProcess,
		console: console,
	}

	registerHostLaunchCleanup(t, owned)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	select {
	case <-ownedProcess.Done():
	case <-ctx.Done():
		t.Fatal("fixture process did not exit")
	}

	termination, err := newHostTermination(owned)
	if err != nil {
		t.Fatal(err)
	}

	if err := termination.cleanup(); err != nil {
		t.Fatal(err)
	}

	if _, err := console.Stat(); err == nil {
		t.Fatal("cleanup did not release console evidence handle")
	}

	if _, err := os.Stat(console.Name()); err != nil {
		t.Fatalf("cleanup did not preserve console evidence: %v", err)
	}
}

func TestHostTerminationInvalidOwnedProcess(t *testing.T) {
	for _, owned := range []*hostProcess{
		nil,
		{},
	} {
		termination, err := newHostTermination(owned)

		if termination != nil ||
			!errors.Is(err, errHostTerminationUnavailable) {
			t.Fatalf("invalid owned process = %v", err)
		}
	}
}

func TestHostTerminationZeroValue(t *testing.T) {
	var termination hostTermination

	if err := termination.request(t.Context()); !errors.Is(
		err,
		errHostTerminationUnavailable,
	) {
		t.Fatalf("zero value request = %v", err)
	}

	if _, err := termination.waitForExit(t.Context()); !errors.Is(
		err,
		errHostTerminationUnavailable,
	) {
		t.Fatalf("zero value wait = %v", err)
	}

	if err := termination.cleanup(); !errors.Is(
		err,
		errHostTerminationUnavailable,
	) {
		t.Fatalf("zero value cleanup = %v", err)
	}
}
