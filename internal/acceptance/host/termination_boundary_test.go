package host

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

func TestHostTerminationCleanupCannotQualifyControlledExit(t *testing.T) {
	done := make(chan struct{})

	waits := 0

	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done:      done,
			interrupt: func() error { return nil },
			wait: func(context.Context) (process.ExitResult, error) {
				waits++

				if waits == 1 {
					close(done)
				}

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

	if err := termination.cleanup(); err != nil {
		t.Fatal(err)
	}

	_, err := termination.waitForExit(t.Context())

	if !errors.Is(err, errHostTerminationCleanupStarted) {
		t.Fatalf("cleanup qualified controlled exit: %v", err)
	}

	if err := termination.request(t.Context()); !errors.Is(
		err,
		errHostTerminationCleanupStarted,
	) {
		t.Fatalf("cleanup permitted controlled interrupt: %v", err)
	}

	if waits != 1 {
		t.Fatalf("cleanup qualification invoked another wait: %d", waits)
	}
}

func TestHostTerminationCancellationDuringInterrupt(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := make(chan struct{})
	interrupts := 0

	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done: done,
			interrupt: func() error {
				interrupts++
				cancel()

				return nil
			},
			wait: func(context.Context) (process.ExitResult, error) {
				close(done)
				return process.ExitResult{}, nil
			},
			kill: unexpectedHostTerminationOperation(t),
		},
	)

	if err := termination.request(ctx); !errors.Is(
		err,
		context.Canceled,
	) {
		t.Fatalf("cancelled interrupt = %v", err)
	}

	if err := termination.cleanup(); err != nil {
		t.Fatal(err)
	}

	if interrupts != 1 {
		t.Fatalf("interrupt duplicated after cancellation: %d", interrupts)
	}
}

func TestHostTerminationCleanupDeadlineExitRace(t *testing.T) {
	done := make(chan struct{})
	waits := 0

	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done:      done,
			interrupt: func() error { return nil },
			wait: func(context.Context) (process.ExitResult, error) {
				waits++

				if waits == 1 {
					close(done)

					return process.ExitResult{},
						context.DeadlineExceeded
				}

				return process.ExitResult{}, nil
			},
			kill: unexpectedHostTerminationOperation(t),
		},
	)

	if err := termination.cleanup(); err != nil || waits != 2 {
		t.Fatalf("concurrent exit cleanup = %v, waits=%d", err, waits)
	}
}

func TestHostTerminationCleanupUnobservedExit(t *testing.T) {
	kills := 0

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
			kill: func() error {
				kills++
				return nil
			},
		},
	)

	err := termination.cleanup()

	if !errors.Is(err, errHostCleanupIncomplete) ||
		!errors.Is(err, errHostTerminationUnobservedExit) ||
		kills != 1 {
		t.Fatalf("unobserved cleanup = %v, kills=%d", err, kills)
	}
}

func TestHostTerminationParentDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		2*time.Second,
	)
	defer cancel()

	parentDeadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("missing parent deadline")
	}

	done := make(chan struct{})

	termination := requireHostTermination(
		t,
		hostTerminationOperations{
			done:      done,
			interrupt: func() error { return nil },
			wait: func(ctx context.Context) (process.ExitResult, error) {
				deadline, ok := ctx.Deadline()

				if !ok || !deadline.Equal(parentDeadline) {
					t.Fatal("controlled wait extended parent deadline")
				}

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

	if _, err := termination.waitForExit(ctx); err != nil {
		t.Fatal(err)
	}
}
