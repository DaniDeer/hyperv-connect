package guest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

type guestServiceProcessTestHandle struct {
	waitCalls int
	killCalls int

	wait func(context.Context) (process.ExitResult, error)
	kill func() error
}

func (handle *guestServiceProcessTestHandle) Wait(
	ctx context.Context,
) (process.ExitResult, error) {
	handle.waitCalls++

	if handle.wait != nil {
		return handle.wait(ctx)
	}

	return process.ExitResult{
		Code:       0,
		Successful: true,
	}, nil
}

func (handle *guestServiceProcessTestHandle) Kill() error {
	handle.killCalls++

	if handle.kill != nil {
		return handle.kill()
	}

	return nil
}

func guestServiceProcessTestStart(
	handle *guestServiceProcessTestHandle,
) guestServiceProcessStart {
	return func(context.Context) (guestServiceProcess, error) {
		return handle, nil
	}
}

func assertGuestServiceProcessCalls(
	t *testing.T,
	handle *guestServiceProcessTestHandle,
	waits int,
	kills int,
) {
	t.Helper()

	if handle.waitCalls != waits || handle.killCalls != kills {
		t.Fatalf(
			"process operations: waits=%d want=%d kills=%d want=%d",
			handle.waitCalls,
			waits,
			handle.killCalls,
			kills,
		)
	}
}

func assertGuestServiceProcessFailure(
	t *testing.T,
	err error,
	causes ...error,
) {
	t.Helper()

	if !errors.Is(err, errGuestServiceProcessFailed) {
		t.Fatalf("unexpected process failure: %v", err)
	}

	for _, cause := range causes {
		if !errors.Is(err, cause) {
			t.Fatalf("missing process failure evidence: %v", err)
		}
	}
}

func TestGuestServiceProcessSuccessfulExit(t *testing.T) {
	handle := &guestServiceProcessTestHandle{}

	err := runGuestServiceProcessWith(
		t.Context(),
		time.Second,
		guestServiceProcessTestStart(handle),
	)

	if err != nil {
		t.Fatalf("successful execution failed: %v", err)
	}

	assertGuestServiceProcessCalls(t, handle, 1, 0)
}

func TestGuestServiceProcessUnsuccessfulExit(t *testing.T) {
	handle := &guestServiceProcessTestHandle{
		wait: func(context.Context) (process.ExitResult, error) {
			return process.ExitResult{
				Code:       7,
				Successful: false,
			}, nil
		},
	}

	err := runGuestServiceProcessWith(
		t.Context(),
		time.Second,
		guestServiceProcessTestStart(handle),
	)

	assertGuestServiceProcessFailure(t, err)

	assertGuestServiceProcessCalls(t, handle, 1, 0)
}

func TestGuestServiceProcessInconsistentExit(t *testing.T) {
	for _, result := range []process.ExitResult{
		{Code: 7, Successful: true},
		{Code: 0, Successful: false},
		{Code: -1, Successful: true},
	} {
		handle := &guestServiceProcessTestHandle{
			wait: func(context.Context) (process.ExitResult, error) {
				return result, nil
			},
		}

		err := runGuestServiceProcessWith(
			t.Context(),
			time.Second,
			guestServiceProcessTestStart(handle),
		)

		assertGuestServiceProcessFailure(t, err)

		assertGuestServiceProcessCalls(t, handle, 1, 0)
	}
}

func TestGuestServiceProcessAcquisitionFailure(t *testing.T) {
	cause := errors.New("process acquisition failed")

	starts := 0

	err := runGuestServiceProcessWith(
		t.Context(),
		time.Second,
		func(context.Context) (guestServiceProcess, error) {
			starts++

			return nil, cause
		},
	)

	assertGuestServiceProcessFailure(t, err, cause)

	if starts != 1 {
		t.Fatalf("unexpected acquisition count: %d", starts)
	}
}

func TestGuestServiceProcessMissingAcquisition(t *testing.T) {
	starts := 0

	err := runGuestServiceProcessWith(
		t.Context(),
		time.Second,
		func(context.Context) (guestServiceProcess, error) {
			starts++

			return nil, nil
		},
	)

	assertGuestServiceProcessFailure(t, err)

	if starts != 1 {
		t.Fatalf("unexpected acquisition count: %d", starts)
	}
}

func TestGuestServiceProcessInconsistentAcquisition(t *testing.T) {
	cause := errors.New("inconsistent acquisition")

	handle := &guestServiceProcessTestHandle{}

	err := runGuestServiceProcessWith(
		t.Context(),
		time.Second,
		func(context.Context) (guestServiceProcess, error) {
			return handle, cause
		},
	)

	assertGuestServiceProcessFailure(t, err, cause)

	assertGuestServiceProcessCalls(t, handle, 1, 1)
}

func TestGuestServiceProcessCancelledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	starts := 0

	err := runGuestServiceProcessWith(
		ctx,
		time.Second,
		func(context.Context) (guestServiceProcess, error) {
			starts++

			return nil, nil
		},
	)

	assertGuestServiceProcessFailure(t, err, context.Canceled)

	if starts != 0 {
		t.Fatal("cancelled execution acquired a process")
	}
}

func TestGuestServiceProcessExpiredParentDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	starts := 0

	err := runGuestServiceProcessWith(
		ctx,
		time.Second,
		func(context.Context) (guestServiceProcess, error) {
			starts++

			return nil, nil
		},
	)

	assertGuestServiceProcessFailure(
		t,
		err,
		context.DeadlineExceeded,
	)

	if starts != 0 {
		t.Fatal("expired execution acquired a process")
	}
}

func TestGuestServiceProcessCancelledAfterAcquisition(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	handle := &guestServiceProcessTestHandle{}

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

func TestGuestServiceProcessCancelledDuringWait(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	handle := &guestServiceProcessTestHandle{}

	handle.wait = func(
		waitContext context.Context,
	) (process.ExitResult, error) {
		if handle.waitCalls == 1 {
			cancel()

			return process.ExitResult{}, waitContext.Err()
		}

		if waitContext.Err() != nil {
			t.Fatal("cleanup inherited execution cancellation")
		}

		return process.ExitResult{
			Code:       -1,
			Successful: false,
		}, nil
	}

	err := runGuestServiceProcessWith(
		ctx,
		time.Second,
		guestServiceProcessTestStart(handle),
	)

	assertGuestServiceProcessFailure(t, err, context.Canceled)

	assertGuestServiceProcessCalls(t, handle, 2, 1)
}

func TestGuestServiceProcessCommandTimeout(t *testing.T) {
	handle := &guestServiceProcessTestHandle{}

	handle.wait = func(
		ctx context.Context,
	) (process.ExitResult, error) {
		if handle.waitCalls == 1 {
			<-ctx.Done()

			return process.ExitResult{}, ctx.Err()
		}

		return process.ExitResult{
			Code:       -1,
			Successful: false,
		}, nil
	}

	err := runGuestServiceProcessWith(
		t.Context(),
		20*time.Millisecond,
		guestServiceProcessTestStart(handle),
	)

	assertGuestServiceProcessFailure(
		t,
		err,
		context.DeadlineExceeded,
	)

	assertGuestServiceProcessCalls(t, handle, 2, 1)
}

func TestGuestServiceProcessWaitFailure(t *testing.T) {
	cause := errors.New("exit observation failed")

	handle := &guestServiceProcessTestHandle{}

	handle.wait = func(
		context.Context,
	) (process.ExitResult, error) {
		if handle.waitCalls == 1 {
			return process.ExitResult{}, cause
		}

		return process.ExitResult{
			Code:       -1,
			Successful: false,
		}, nil
	}

	err := runGuestServiceProcessWith(
		t.Context(),
		time.Second,
		guestServiceProcessTestStart(handle),
	)

	assertGuestServiceProcessFailure(t, err, cause)

	assertGuestServiceProcessCalls(t, handle, 2, 1)
}

func TestGuestServiceProcessTerminationFailure(t *testing.T) {
	waitCause := errors.New("execution wait failed")
	killCause := errors.New("termination failed")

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

		return process.ExitResult{
			Code:       0,
			Successful: true,
		}, nil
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
	)

	assertGuestServiceProcessCalls(t, handle, 2, 1)
}

func TestGuestServiceProcessCleanupWaitFailure(t *testing.T) {
	waitCause := errors.New("execution wait failed")
	cleanupCause := errors.New("cleanup wait failed")

	handle := &guestServiceProcessTestHandle{}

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
		cleanupCause,
	)

	assertGuestServiceProcessCalls(t, handle, 2, 1)
}

func TestGuestServiceProcessCancellationWithObservedExit(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	handle := &guestServiceProcessTestHandle{
		wait: func(context.Context) (process.ExitResult, error) {
			cancel()

			return process.ExitResult{
				Code:       0,
				Successful: true,
			}, nil
		},
	}

	err := runGuestServiceProcessWith(
		ctx,
		time.Second,
		guestServiceProcessTestStart(handle),
	)

	assertGuestServiceProcessFailure(t, err, context.Canceled)

	assertGuestServiceProcessCalls(t, handle, 1, 0)
}

func TestGuestServiceProcessBoundedExecutionContext(t *testing.T) {
	handle := &guestServiceProcessTestHandle{}

	var executionContext context.Context

	handle.wait = func(
		ctx context.Context,
	) (process.ExitResult, error) {
		if ctx != executionContext {
			t.Fatal("wait replaced execution context")
		}

		return process.ExitResult{
			Code:       0,
			Successful: true,
		}, nil
	}

	err := runGuestServiceProcessWith(
		t.Context(),
		time.Second,
		func(ctx context.Context) (guestServiceProcess, error) {
			deadline, available := ctx.Deadline()

			if !available ||
				time.Until(deadline) <= 0 ||
				time.Until(deadline) > time.Second {
				t.Fatalf("invalid execution deadline: %v", deadline)
			}

			executionContext = ctx

			return handle, nil
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	assertGuestServiceProcessCalls(t, handle, 1, 0)
}

func TestGuestServiceProcessIndependentCleanupContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	handle := &guestServiceProcessTestHandle{}

	handle.wait = func(
		cleanup context.Context,
	) (process.ExitResult, error) {
		deadline, available := cleanup.Deadline()

		if cleanup.Err() != nil ||
			!available ||
			time.Until(deadline) <= 0 ||
			time.Until(deadline) > 5*time.Second {
			t.Fatalf("invalid cleanup context: %v", cleanup.Err())
		}

		return process.ExitResult{
			Code:       -1,
			Successful: false,
		}, nil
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

func TestGuestServiceProcessInvalidDependencies(t *testing.T) {
	starts := 0

	start := func(context.Context) (guestServiceProcess, error) {
		starts++

		return nil, nil
	}

	for _, timeout := range []time.Duration{
		0,
		-time.Second,
		121 * time.Second,
	} {
		err := runGuestServiceProcessWith(
			t.Context(),
			timeout,
			start,
		)

		assertGuestServiceProcessFailure(t, err)
	}

	err := runGuestServiceProcessWith(
		t.Context(),
		time.Second,
		nil,
	)

	assertGuestServiceProcessFailure(t, err)

	err = runGuestServiceProcessWith(
		nil, //nolint:staticcheck // Explicit invalid-context regression.
		time.Second,
		start,
	)

	assertGuestServiceProcessFailure(t, err)

	if starts != 0 {
		t.Fatal("invalid execution dependencies acquired a process")
	}
}
