package host

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func TestHostRuntimeOrchestrationInvalidMode(t *testing.T) {
	f := newHostRuntimeTestFixture(t, profile.Mode("invalid"))

	err := runHostRuntime(
		context.Background(),
		f.mode,
		runtimeTestRunID,
		f.operations(),
	)

	if !errors.Is(err, errHostRuntimeUnavailable) ||
		!slices.Equal(f.calls, []string{"cleanup"}) ||
		f.cleanupRuns != 1 {
		t.Fatalf("invalid mode: calls=%v cleanup=%d err=%v",
			f.calls, f.cleanupRuns, err)
	}
}

func TestHostRuntimeOrchestrationMissingCleanup(t *testing.T) {
	f := newHostRuntimeTestFixture(t, profile.ModeStandard)
	ops := f.operations()
	ops.cleanup = nil

	err := runHostRuntime(
		context.Background(), f.mode, runtimeTestRunID, ops,
	)

	if !errors.Is(err, errHostRuntimeUnavailable) || len(f.calls) != 0 {
		t.Fatalf("missing cleanup: calls=%v err=%v", f.calls, err)
	}
}

func TestHostRuntimeOrchestrationNilContext(t *testing.T) {
	f := newHostRuntimeTestFixture(t, profile.ModeStandard)

	err := runHostRuntime(
		nil, f.mode, runtimeTestRunID, f.operations(), //nolint:staticcheck // Deliberately verify nil context rejection.
	)

	if !errors.Is(err, errHostRuntimeUnavailable) ||
		!slices.Equal(f.calls, []string{"cleanup"}) {
		t.Fatalf("nil context: calls=%v err=%v", f.calls, err)
	}
}

func TestHostRuntimeOrchestrationExpiredDeadline(t *testing.T) {
	f := newHostRuntimeTestFixture(t, profile.ModeStandard)

	ctx, cancel := context.WithDeadline(
		context.Background(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	err := runHostRuntime(
		ctx, f.mode, runtimeTestRunID, f.operations(),
	)

	if !errors.Is(err, context.DeadlineExceeded) ||
		!slices.Equal(f.calls, []string{"cleanup"}) {
		t.Fatalf("expired deadline: calls=%v err=%v", f.calls, err)
	}
}

func TestHostRuntimeOrchestrationAlreadyExited(t *testing.T) {
	f := newHostRuntimeTestFixture(t, profile.ModeStandard)
	close(f.done)

	err := runHostRuntime(
		context.Background(), f.mode, runtimeTestRunID, f.operations(),
	)

	if !errors.Is(err, errHostTerminationProcessExited) ||
		!slices.Equal(f.calls, []string{"cleanup"}) {
		t.Fatalf("already exited: calls=%v err=%v", f.calls, err)
	}
}

func TestHostRuntimeOrchestrationExitBetweenPhases(t *testing.T) {
	for _, stage := range []string{
		"listener", "announce", "initial",
		"baseline", "saturation", "recovery",
	} {
		t.Run(stage, func(t *testing.T) {
			f := newHostRuntimeTestFixture(t, profile.ModeCapacity)

			f.after = func(name string) {
				if name == stage {
					close(f.done)
				}
			}

			err := runHostRuntime(
				context.Background(),
				f.mode,
				runtimeTestRunID,
				f.operations(),
			)

			if !errors.Is(err, errHostTerminationProcessExited) ||
				f.cleanupRuns != 1 ||
				slices.Contains(f.calls, "shutdown") ||
				len(f.calls) < 2 ||
				f.calls[len(f.calls)-2] != stage {
				t.Fatalf("exit at %s: calls=%v cleanup=%d err=%v",
					stage, f.calls, f.cleanupRuns, err)
			}
		})
	}
}
