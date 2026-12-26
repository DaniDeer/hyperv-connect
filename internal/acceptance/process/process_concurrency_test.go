package process_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

func TestProcessConcurrentWaiters(t *testing.T) {
	owned := startProcessFixture(
		t,
		processSpecFixture(t, "success"),
	)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	const waiters = 8

	type observation struct {
		result process.ExitResult
		err    error
	}

	observations := make(chan observation, waiters)

	for range waiters {
		go func() {
			result, err := owned.Wait(ctx)

			observations <- observation{
				result: result,
				err:    err,
			}
		}()
	}

	for range waiters {
		observed := <-observations

		if observed.err != nil ||
			observed.result.Code != 0 ||
			!observed.result.Successful {
			t.Errorf("unexpected concurrent observation: %+v", observed)
		}
	}
}

func TestProcessExpiredWaitDeadline(t *testing.T) {
	owned := startProcessFixture(
		t,
		processSpecFixture(t, "running"),
	)

	ctx, cancel := context.WithDeadline(
		context.Background(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	result, err := owned.Wait(ctx)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Wait() error = %v, want deadline exceeded", err)
	}

	if result != (process.ExitResult{}) {
		t.Errorf("unexpected unobserved exit result: %+v", result)
	}

	select {
	case <-owned.Done():
		t.Error("expired wait deadline terminated the process")
	default:
	}
}

func TestProcessUnavailable(t *testing.T) {
	var zero process.Process

	for _, owned := range []*process.Process{nil, &zero} {
		if owned.PID() != 0 || owned.Done() != nil {
			t.Error("unexpected unavailable process identity")
		}

		result, err := owned.Wait(context.Background())

		if !errors.Is(err, process.ErrProcessUnavailable) {
			t.Errorf("Wait() error = %v", err)
		}

		if result != (process.ExitResult{}) {
			t.Errorf("unexpected exit result: %+v", result)
		}

		if err := owned.Kill(); !errors.Is(
			err,
			process.ErrProcessUnavailable,
		) {
			t.Errorf("Kill() error = %v", err)
		}
	}
}
