package lifecycle

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestRuntimeShutdown(t *testing.T) {
	runtime := New(context.Background())
	defer runtime.Stop()

	const handlers = 8

	releases := make([]func(), 0, handlers)
	contexts := make([]context.Context, 0, handlers)

	for i := 0; i < handlers; i++ {
		ctx, release, err := runtime.Acquire()
		if err != nil {
			t.Fatal(err)
		}

		defer release()

		contexts = append(contexts, ctx)
		releases = append(releases, release)
	}

	if runtime.Active() != handlers {
		t.Fatal("unexpected active handler count")
	}

	runtime.Stop()

	for _, ctx := range contexts {
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatal("handler context was not canceled")
		}
	}

	if _, _, err := runtime.Acquire(); !errors.Is(
		err,
		ErrStopping,
	) {
		t.Fatalf("expected admission rejection, got %v", err)
	}

	waitCtx, cancel := context.WithTimeout(
		context.Background(),
		50*time.Millisecond,
	)
	defer cancel()

	if err := runtime.Wait(waitCtx); !errors.Is(
		err,
		context.DeadlineExceeded,
	) {
		t.Fatalf("expected incomplete shutdown, got %v", err)
	}

	if runtime.Active() != handlers {
		t.Fatal("handlers released prematurely")
	}

	for _, release := range releases {
		release()
		release()
	}

	waitCtx, cancel = context.WithTimeout(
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

	runtime.Stop()

	t.Log("Runtime cancellation propagated")
	t.Log("New handler admission rejected")
	t.Log("Shutdown waited for explicit handler release")
	t.Log("Repeated stop and release remained safe")
}

func TestRuntimeConcurrentAdmissionAndShutdown(t *testing.T) {
	const (
		iterations = 100
		workers    = 32
	)

	for iteration := 0; iteration < iterations; iteration++ {
		runtime := New(context.Background())

		start := make(chan struct{})

		var wg sync.WaitGroup

		for i := 0; i < workers; i++ {
			wg.Add(1)

			go func() {
				defer wg.Done()

				<-start

				ctx, release, err := runtime.Acquire()
				if err != nil {
					if !errors.Is(err, ErrStopping) {
						t.Errorf(
							"unexpected admission error: %v",
							err,
						)
					}

					return
				}

				defer release()

				<-ctx.Done()
			}()
		}

		close(start)

		runtime.Stop()

		waitCtx, cancel := context.WithTimeout(
			context.Background(),
			2*time.Second,
		)

		err := runtime.Wait(waitCtx)
		cancel()

		if err != nil {
			t.Fatal(err)
		}

		wg.Wait()

		if runtime.Active() != 0 {
			t.Fatal("runtime leaked admitted handlers")
		}
	}

	t.Log("Concurrent admission and shutdown verified")
}

func TestRuntimeIndependentReconnection(t *testing.T) {
	first := New(context.Background())

	ctx, release, err := first.Acquire()
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	first.Stop()
	release()

	waitCtx, cancel := context.WithTimeout(
		context.Background(),
		time.Second,
	)
	defer cancel()

	if err := first.Wait(waitCtx); err != nil {
		t.Fatal(err)
	}

	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal("previous runtime context remains active")
	}

	second := New(context.Background())
	defer second.Stop()

	nextCtx, nextRelease, err := second.Acquire()
	if err != nil {
		t.Fatal(err)
	}
	defer nextRelease()

	if err := nextCtx.Err(); err != nil {
		t.Fatalf("new runtime inherited cancellation: %v", err)
	}

	if second.Active() != 1 || first.Active() != 0 {
		t.Fatal("runtime handler state is not independent")
	}

	t.Log("Independent runtime reconnection verified")
}

func TestRuntimeParentCancellation(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()

	runtime := New(parent)
	defer runtime.Stop()

	ctx, release, err := runtime.Acquire()
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	cancel()

	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal("parent cancellation was not propagated")
	}

	if _, _, err := runtime.Acquire(); !errors.Is(
		err,
		context.Canceled,
	) {
		t.Fatalf("expected canceled runtime, got %v", err)
	}

	runtime.Stop()
	release()

	waitCtx, waitCancel := context.WithTimeout(
		context.Background(),
		time.Second,
	)
	defer waitCancel()

	if err := runtime.Wait(waitCtx); err != nil {
		t.Fatal(err)
	}
}
