package framework_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/framework"
)

type boundaryCheck func(context.Context) error

type adapterProgress struct {
	calls atomic.Int32
}

func (p *adapterProgress) Wait(framework.WaitObservation) error {
	p.calls.Add(1)
	return errors.New("unexpected wait observation")
}

func (p *adapterProgress) Resume() error {
	p.calls.Add(1)
	return errors.New("unexpected resume observation")
}

func TestCheckBoundary(t *testing.T) {
	t.Parallel()

	t.Run("named function type", func(t *testing.T) {
		var check boundaryCheck = func(context.Context) error {
			return nil
		}

		adapted := framework.Check(check)

		if adapted == nil {
			t.Fatal("named check function rejected")
		}

		if err := adapted(context.Background(), nil); err != nil {
			t.Fatalf("named check failed: %v", err)
		}
	})

	t.Run("nil named function", func(t *testing.T) {
		var check boundaryCheck

		if framework.Check(check) != nil {
			t.Fatal("nil named check produced an operation")
		}
	})

	t.Run("cancelled context", func(t *testing.T) {
		cause := errors.New("cancelled acceptance")

		ctx, cancel := context.WithCancelCause(context.Background())
		defer cancel(nil)

		cancel(cause)

		calls := 0

		adapted := framework.Check(func(actual context.Context) error {
			calls++

			if actual != ctx {
				t.Error("cancelled context replaced")
			}

			if !errors.Is(actual.Err(), context.Canceled) {
				t.Error("cancellation state lost")
			}

			return context.Cause(actual)
		})

		if adapted == nil {
			t.Fatal("cancelled-context check was not adapted")
		}

		if err := adapted(ctx, nil); !errors.Is(err, cause) {
			t.Fatalf("cancellation cause lost: %v", err)
		}

		if calls != 1 {
			t.Fatalf("expected one check invocation, got %d", calls)
		}
	})

	t.Run("expired deadline", func(t *testing.T) {
		deadline := time.Unix(1, 0)

		ctx, cancel := context.WithDeadline(
			context.Background(),
			deadline,
		)
		defer cancel()

		adapted := framework.Check(func(actual context.Context) error {
			observed, exists := actual.Deadline()

			if !exists || !observed.Equal(deadline) {
				t.Error("established deadline changed")
			}

			if actual != ctx {
				t.Error("expired context replaced")
			}

			return actual.Err()
		})

		if adapted == nil {
			t.Fatal("expired-context check was not adapted")
		}

		if err := adapted(ctx, nil); !errors.Is(
			err,
			context.DeadlineExceeded,
		) {
			t.Fatalf("deadline failure lost: %v", err)
		}
	})

	t.Run("no implicit deadline", func(t *testing.T) {
		adapted := framework.Check(func(ctx context.Context) error {
			if _, exists := ctx.Deadline(); exists {
				t.Error("adapter introduced an implicit deadline")
			}

			return nil
		})

		if adapted == nil {
			t.Fatal("valid check was not adapted")
		}

		if err := adapted(context.Background(), nil); err != nil {
			t.Fatalf("check failed: %v", err)
		}
	})

	t.Run("progress isolation", func(t *testing.T) {
		progress := &adapterProgress{}

		adapted := framework.Check(func(context.Context) error {
			return nil
		})

		if adapted == nil {
			t.Fatal("valid check was not adapted")
		}

		if err := adapted(context.Background(), progress); err != nil {
			t.Fatalf("check failed: %v", err)
		}

		if calls := progress.calls.Load(); calls != 0 {
			t.Fatalf("adapter invoked progress %d times", calls)
		}
	})

	t.Run("failure does not trigger retry", func(t *testing.T) {
		var calls atomic.Int32

		failure := errors.New("technical failure")

		adapted := framework.Check(func(context.Context) error {
			calls.Add(1)
			return failure
		})

		if adapted == nil {
			t.Fatal("valid check was not adapted")
		}

		if err := adapted(context.Background(), nil); !errors.Is(
			err,
			failure,
		) {
			t.Fatalf("original failure lost: %v", err)
		}

		if actual := calls.Load(); actual != 1 {
			t.Fatalf("unexpected invocation count: %d", actual)
		}
	})

	t.Run("synchronous completion", func(t *testing.T) {
		var finished atomic.Bool

		adapted := framework.Check(func(context.Context) error {
			defer finished.Store(true)
			return nil
		})

		if adapted == nil {
			t.Fatal("valid check was not adapted")
		}

		if err := adapted(context.Background(), nil); err != nil {
			t.Fatalf("check failed: %v", err)
		}

		if !finished.Load() {
			t.Fatal("operation returned before the check completed")
		}
	})

	t.Run("panic is not hidden", func(t *testing.T) {
		const marker = "unexpected technical panic"

		adapted := framework.Check(func(context.Context) error {
			panic(marker)
		})

		if adapted == nil {
			t.Fatal("valid check was not adapted")
		}

		defer func() {
			if recovered := recover(); recovered != marker {
				t.Errorf("original panic not preserved: %v", recovered)
			}
		}()

		_ = adapted(context.Background(), nil)
	})

	t.Run("independent adapters", func(t *testing.T) {
		firstError := errors.New("first check")
		secondError := errors.New("second check")

		first := framework.Check(func(context.Context) error {
			return firstError
		})

		second := framework.Check(func(context.Context) error {
			return secondError
		})

		if first == nil || second == nil {
			t.Fatal("valid check was not adapted")
		}

		for range 3 {
			if err := first(context.Background(), nil); !errors.Is(
				err,
				firstError,
			) {
				t.Fatalf("first check identity lost: %v", err)
			}

			if err := second(context.Background(), nil); !errors.Is(
				err,
				secondError,
			) {
				t.Fatalf("second check identity lost: %v", err)
			}
		}
	})

	t.Run("concurrent adapter reuse", func(t *testing.T) {
		type key struct{}

		adapted := framework.Check(func(ctx context.Context) error {
			failure, ok := ctx.Value(key{}).(error)

			if !ok {
				return errors.New("missing check context")
			}

			return failure
		})

		if adapted == nil {
			t.Fatal("valid check was not adapted")
		}

		for index := range 8 {
			t.Run(fmt.Sprintf("execution-%d", index), func(t *testing.T) {
				t.Parallel()

				expected := fmt.Errorf("execution %d", index)

				ctx := context.WithValue(
					context.Background(),
					key{},
					expected,
				)

				if err := adapted(ctx, nil); !errors.Is(err, expected) {
					t.Fatalf("execution identity lost: %v", err)
				}
			})
		}
	})
}
