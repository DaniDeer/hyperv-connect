package lifecycle

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRuntimeStopWithCause(t *testing.T) {
	runtime := New(t.Context())
	defer runtime.Stop()

	ctx, release, err := runtime.Acquire()
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	failure := errors.New("runtime service failure")

	runtime.StopWithCause(failure)

	if !errors.Is(context.Cause(ctx), failure) {
		t.Fatal("cancellation cause was not propagated")
	}

	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal("runtime cancellation contract changed")
	}

	if _, _, err := runtime.Acquire(); !errors.Is(err, ErrStopping) {
		t.Fatalf("unexpected admission result: %v", err)
	}

	runtime.StopWithCause(errors.New("second failure"))
	runtime.Stop()

	if !errors.Is(context.Cause(ctx), failure) {
		t.Fatal("initial cancellation cause was overwritten")
	}

	if runtime.Active() != 1 {
		t.Fatal("active handler released prematurely")
	}

	release()

	waitCtx, cancel := context.WithTimeout(
		context.Background(),
		time.Second,
	)
	defer cancel()

	if err := runtime.Wait(waitCtx); err != nil {
		t.Fatal(err)
	}

	if runtime.Active() != 0 {
		t.Fatal("handler resources not released")
	}
}

func TestRuntimeStopPreservesNormalCause(t *testing.T) {
	runtime := New(t.Context())

	runtime.Stop()
	runtime.StopWithCause(errors.New("late service failure"))

	if !errors.Is(
		context.Cause(runtime.Context()),
		context.Canceled,
	) {
		t.Fatal("normal cancellation cause was overwritten")
	}
}

func TestRuntimeStopPreservesParentCause(t *testing.T) {
	parent, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)

	runtime := New(parent)
	defer runtime.Stop()

	failure := errors.New("parent cancellation cause")

	cancel(failure)

	runtime.StopWithCause(errors.New("late runtime failure"))

	if !errors.Is(
		context.Cause(runtime.Context()),
		failure,
	) {
		t.Fatal("parent cancellation cause was overwritten")
	}
}
