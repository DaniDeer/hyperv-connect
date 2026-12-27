package host

import (
	"context"
	"fmt"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

func TestHostTerminationCleanupWrappedGraceDeadline(t *testing.T) {
	done := make(chan struct{})
	interrupts := 0
	kills := 0
	waits := 0

	termination, err := newHostTerminationWith(
		hostTerminationOperations{
			done: done,
			interrupt: func() error {
				interrupts++
				return nil
			},
			wait: func(context.Context) (process.ExitResult, error) {
				waits++

				if waits == 1 {
					return process.ExitResult{}, fmt.Errorf(
						"grace observation: %w",
						context.DeadlineExceeded,
					)
				}

				return process.ExitResult{
					Code:       1,
					Successful: false,
				}, nil
			},
			kill: func() error {
				kills++
				close(done)
				return nil
			},
		},
	)
	if err != nil {
		t.Fatalf("newHostTerminationWith(): %v", err)
	}

	if err := termination.cleanup(); err != nil {
		t.Fatalf("wrapped grace deadline prevented cleanup: %v", err)
	}

	if interrupts != 1 || kills != 1 || waits != 2 {
		t.Fatalf(
			"unexpected cleanup operations: interrupts=%d kills=%d waits=%d",
			interrupts,
			kills,
			waits,
		)
	}

	if !termination.exited() || !termination.cleanupStarted {
		t.Fatal("owned process cleanup was not established")
	}
}
