package guest

import (
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

func TestGuestServiceProcessCombinedCleanupFailure(t *testing.T) {
	waitCause := errors.New("initial observation failed")
	killCause := errors.New("termination request failed")
	cleanupCause := errors.New("cleanup observation failed")

	handle := &guestServiceProcessTestHandle{
		kill: func() error {
			return killCause
		},
	}

	handle.wait = func(
		context.Context,
	) (process.ExitResult, error) {
		if handle.waitCalls == 1 {
			return process.ExitResult{}, waitCause
		}

		return process.ExitResult{}, cleanupCause
	}

	err := runGuestServiceProcessWith(
		t.Context(),
		time.Second,
		guestServiceProcessTestStart(handle),
	)

	assertGuestServiceProcessFailure(
		t,
		err,
		errGuestServiceProcessCleanupFailed,
		waitCause,
		killCause,
		cleanupCause,
	)

	assertGuestServiceProcessCalls(t, handle, 2, 1)
}

func TestGuestServiceProcessAcquisitionCombinedFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	cause := errors.New("acquisition completed inconsistently")

	handle := &guestServiceProcessTestHandle{}

	err := runGuestServiceProcessWith(
		ctx,
		time.Second,
		func(context.Context) (guestServiceProcess, error) {
			cancel()

			return handle, cause
		},
	)

	assertGuestServiceProcessFailure(
		t,
		err,
		cause,
		context.Canceled,
	)

	assertGuestServiceProcessCalls(t, handle, 1, 1)
}

func TestGuestServiceProcessParentDeadlinePropagation(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		2*time.Second,
	)
	defer cancel()

	expected, available := ctx.Deadline()
	if !available {
		t.Fatal("missing parent deadline")
	}

	handle := &guestServiceProcessTestHandle{
		wait: func(
			ctx context.Context,
		) (process.ExitResult, error) {
			actual, available := ctx.Deadline()

			if !available || !actual.Equal(expected) {
				t.Fatalf(
					"execution deadline: actual=%v want=%v",
					actual,
					expected,
				)
			}

			return process.ExitResult{
				Code:       0,
				Successful: true,
			}, nil
		},
	}

	err := runGuestServiceProcessWith(
		ctx,
		30*time.Second,
		guestServiceProcessTestStart(handle),
	)

	if err != nil {
		t.Fatal(err)
	}

	assertGuestServiceProcessCalls(t, handle, 1, 0)
}

type guestServiceProcessTestContextKey struct{}

func TestGuestServiceProcessCleanupContextValues(t *testing.T) {
	parent := context.WithValue(
		t.Context(),
		guestServiceProcessTestContextKey{},
		"owned-operation",
	)

	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	handle := &guestServiceProcessTestHandle{
		wait: func(
			cleanup context.Context,
		) (process.ExitResult, error) {
			if cleanup.Err() != nil ||
				cleanup.Value(
					guestServiceProcessTestContextKey{},
				) != "owned-operation" {
				t.Fatal("cleanup context ownership changed")
			}

			return process.ExitResult{
				Code:       -1,
				Successful: false,
			}, nil
		},
	}

	err := runGuestServiceProcessWith(
		ctx,
		time.Second,
		func(context.Context) (guestServiceProcess, error) {
			cancel()

			return handle, nil
		},
	)

	assertGuestServiceProcessFailure(t, err, context.Canceled)

	assertGuestServiceProcessCalls(t, handle, 1, 1)
}

// TestGuestServiceProcessChild is executed directly by the
// native lifecycle integration regressions.
func TestGuestServiceProcessChild(t *testing.T) {
	for index, argument := range os.Args {
		if argument != "--guest-service-process-child" {
			continue
		}

		if len(os.Args) <= index+1 {
			t.Fatal("missing child process mode")
		}

		switch os.Args[index+1] {
		case "success":
			os.Exit(0)

		case "failure":
			os.Exit(7)

		case "running":
			time.Sleep(time.Minute)

			t.Fatal("child process was not terminated")

		default:
			t.Fatal("invalid child process mode")
		}
	}
}

func guestServiceProcessNativeFixture(
	t *testing.T,
	mode string,
) process.StreamSpec {
	t.Helper()

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	return process.StreamSpec{
		Executable: executable,
		Arguments: []string{
			"-test.run=^TestGuestServiceProcessChild$",
			"--",
			"--guest-service-process-child",
			mode,
		},
		WorkingDirectory: t.TempDir(),
		Stdout:           io.Discard,
		Stderr:           io.Discard,
		WaitDelay:        5 * time.Second,
	}
}

func acquireGuestServiceProcessNativeFixture(
	t *testing.T,
	execution context.Context,
	spec process.StreamSpec,
) (*process.Process, error) {
	t.Helper()

	owned, err := process.StartWithStreams(spec)
	if err != nil || owned == nil {
		return owned, err
	}

	t.Cleanup(func() {
		if err := owned.Kill(); err != nil {
			t.Errorf("terminate native process fixture: %v", err)
		}

		ctx, cancel := context.WithTimeout(
			context.WithoutCancel(execution),
			10*time.Second,
		)
		defer cancel()

		if _, err := owned.Wait(ctx); err != nil {
			t.Errorf("observe native process fixture: %v", err)
		}
	})

	return owned, nil
}

func assertGuestServiceNativeProcessCompleted(
	t *testing.T,
	owned *process.Process,
) {
	t.Helper()

	if owned == nil {
		t.Fatal("missing native process acquisition")
	}

	select {
	case <-owned.Done():
	default:
		t.Fatal("native process exit was not observed")
	}
}

func TestGuestServiceProcessNativeExit(t *testing.T) {
	for _, mode := range []string{
		"success",
		"failure",
	} {
		t.Run(mode, func(t *testing.T) {
			spec := guestServiceProcessNativeFixture(t, mode)

			var owned *process.Process

			err := runGuestServiceProcessWith(
				t.Context(),
				10*time.Second,
				func(execution context.Context) (guestServiceProcess, error) {
					var startErr error

					owned, startErr =
						acquireGuestServiceProcessNativeFixture(
							t,
							execution,
							spec,
						)

					if owned == nil {
						return nil, startErr
					}

					return owned, startErr
				},
			)

			if mode == "success" {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				assertGuestServiceProcessFailure(t, err)
			}

			assertGuestServiceNativeProcessCompleted(t, owned)

			result, err := owned.Wait(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			if mode == "success" {
				if !result.Successful || result.Code != 0 {
					t.Fatalf("unexpected successful exit: %+v", result)
				}
			} else if result.Successful || result.Code != 7 {
				t.Fatalf("unexpected unsuccessful exit: %+v", result)
			}
		})
	}
}

func TestGuestServiceProcessNativeTimeout(t *testing.T) {
	spec := guestServiceProcessNativeFixture(t, "running")

	var owned *process.Process

	err := runGuestServiceProcessWith(
		t.Context(),
		200*time.Millisecond,
		func(execution context.Context) (guestServiceProcess, error) {
			var startErr error

			owned, startErr =
				acquireGuestServiceProcessNativeFixture(
					t,
					execution,
					spec,
				)

			if owned == nil {
				return nil, startErr
			}

			return owned, startErr
		},
	)

	assertGuestServiceProcessFailure(
		t,
		err,
		context.DeadlineExceeded,
	)

	if errors.Is(err, errGuestServiceProcessCleanupFailed) {
		t.Fatalf("native timeout cleanup failed: %v", err)
	}

	assertGuestServiceNativeProcessCompleted(t, owned)

	result, err := owned.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if result.Successful {
		t.Fatal("terminated process reported successful exit")
	}
}

func TestGuestServiceProcessNativeCancellation(t *testing.T) {
	spec := guestServiceProcessNativeFixture(t, "running")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var owned *process.Process

	err := runGuestServiceProcessWith(
		ctx,
		10*time.Second,
		func(execution context.Context) (guestServiceProcess, error) {
			var startErr error

			owned, startErr =
				acquireGuestServiceProcessNativeFixture(
					t,
					execution,
					spec,
				)

			cancel()

			if owned == nil {
				return nil, startErr
			}

			return owned, startErr
		},
	)

	assertGuestServiceProcessFailure(t, err, context.Canceled)

	if errors.Is(err, errGuestServiceProcessCleanupFailed) {
		t.Fatalf("native cancellation cleanup failed: %v", err)
	}

	assertGuestServiceNativeProcessCompleted(t, owned)
}
