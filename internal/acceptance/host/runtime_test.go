package host

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/hostevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

const runtimeTestRunID = "0123456789abcdef0123456789abcdef"

var errRuntimeTestFailure = errors.New("runtime operation failed")
var errRuntimeTestCleanupFailure = errors.New("runtime cleanup failed")

type hostRuntimeTestFixture struct {
	t           *testing.T
	mode        profile.Mode
	baseline    hostCapacityBaseline
	done        chan struct{}
	calls       []string
	failAt      string
	after       func(string)
	cleanupErr  error
	cleanupRuns int
}

func newHostRuntimeTestFixture(
	t *testing.T,
	mode profile.Mode,
) *hostRuntimeTestFixture {
	t.Helper()

	return &hostRuntimeTestFixture{
		t:        t,
		mode:     mode,
		baseline: capacityTestAcquireBaseline(t),
		done:     make(chan struct{}),
	}
}

func (f *hostRuntimeTestFixture) step(name string) error {
	f.calls = append(f.calls, name)

	if f.after != nil {
		f.after(name)
	}

	if f.failAt == name {
		return errRuntimeTestFailure
	}

	return nil
}

func (f *hostRuntimeTestFixture) operations() hostRuntimeOperations {
	return hostRuntimeOperations{
		done: f.done,
		waitForListener: func(context.Context) error {
			return f.step("listener")
		},
		announceGuest: func(context.Context) error {
			return f.step("announce")
		},
		waitForInitialConnectivity: func(
			_ context.Context,
			capacity bool,
		) error {
			if capacity != (f.mode == profile.ModeCapacity) {
				f.t.Fatal("incorrect initial connectivity mode")
			}
			return f.step("initial")
		},
		waitForCapacityBaseline: func(
			context.Context,
		) (hostCapacityBaseline, error) {
			return f.baseline, f.step("baseline")
		},
		waitForCapacitySaturation: func(
			_ context.Context,
			baseline hostCapacityBaseline,
		) error {
			if baseline != f.baseline {
				f.t.Fatal("capacity baseline changed")
			}
			return f.step("saturation")
		},
		waitForRecovery: func(
			_ context.Context,
			capacity bool,
			baseline hostCapacityBaseline,
		) error {
			if capacity != (f.mode == profile.ModeCapacity) {
				f.t.Fatal("incorrect recovery mode")
			}

			want := hostCapacityBaseline{}
			if capacity {
				want = f.baseline
			}

			if baseline != want {
				f.t.Fatal("incorrect recovery baseline")
			}

			return f.step("recovery")
		},
		shutdown: func(
			_ context.Context,
			runID string,
			verify hostShutdownFinalVerifier,
		) error {
			if runID != runtimeTestRunID || verify == nil {
				f.t.Fatal("incorrect shutdown binding")
			}

			if f.mode == profile.ModeCapacity {
				_, err := verify("", "", hostevidence.ShutdownExpectation{
					InstanceID: "different-instance",
					VMID:       f.baseline.vmID,
					RuntimeID:  2,
				})
				if !errors.Is(err, errInvalidHostCapacityEvidence) {
					f.t.Fatal("capacity verifier lost baseline identity")
				}
			}

			return f.step("shutdown")
		},
		cleanup: func() error {
			f.cleanupRuns++
			f.calls = append(f.calls, "cleanup")
			return f.cleanupErr
		},
	}
}

func TestHostRuntimeOrchestrationStandard(t *testing.T) {
	f := newHostRuntimeTestFixture(t, profile.ModeStandard)
	ops := f.operations()

	// Capacity-only dependencies are not required in standard mode.
	ops.waitForCapacityBaseline = nil
	ops.waitForCapacitySaturation = nil

	err := runHostRuntime(context.Background(), f.mode, runtimeTestRunID, ops)

	want := []string{"listener", "announce", "initial", "recovery", "shutdown"}
	if err != nil || !slices.Equal(f.calls, want) || f.cleanupRuns != 0 {
		t.Fatalf("standard orchestration: calls=%v cleanup=%d err=%v",
			f.calls, f.cleanupRuns, err)
	}
}

func TestHostRuntimeOrchestrationCapacity(t *testing.T) {
	f := newHostRuntimeTestFixture(t, profile.ModeCapacity)

	err := runHostRuntime(context.Background(), f.mode, runtimeTestRunID, f.operations())

	want := []string{
		"listener", "announce", "initial", "baseline",
		"saturation", "recovery", "shutdown",
	}
	if err != nil || !slices.Equal(f.calls, want) || f.cleanupRuns != 0 {
		t.Fatalf("capacity orchestration: calls=%v cleanup=%d err=%v",
			f.calls, f.cleanupRuns, err)
	}
}

func TestHostRuntimeOrchestrationFailures(t *testing.T) {
	stages := []string{
		"listener", "announce", "initial", "baseline",
		"saturation", "recovery", "shutdown",
	}

	for i, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			f := newHostRuntimeTestFixture(t, profile.ModeCapacity)
			f.failAt = stage

			err := runHostRuntime(
				context.Background(), f.mode, runtimeTestRunID, f.operations(),
			)

			want := slices.Clone(stages[:i+1])
			cleanup := 0

			if stage != "shutdown" {
				want = append(want, "cleanup")
				cleanup = 1
			}

			if !errors.Is(err, errRuntimeTestFailure) ||
				!slices.Equal(f.calls, want) ||
				f.cleanupRuns != cleanup {
				t.Fatalf("failure at %s: calls=%v cleanup=%d err=%v",
					stage, f.calls, f.cleanupRuns, err)
			}
		})
	}
}

func TestHostRuntimeOrchestrationCleanupError(t *testing.T) {
	f := newHostRuntimeTestFixture(t, profile.ModeStandard)
	f.failAt = "listener"
	f.cleanupErr = errRuntimeTestCleanupFailure

	err := runHostRuntime(context.Background(), f.mode, runtimeTestRunID, f.operations())

	if !errors.Is(err, errRuntimeTestFailure) ||
		!errors.Is(err, errRuntimeTestCleanupFailure) ||
		f.cleanupRuns != 1 {
		t.Fatalf("cleanup failure not preserved: %v", err)
	}
}

func TestHostRuntimeOrchestrationCancellation(t *testing.T) {
	for _, stage := range []string{
		"listener", "announce", "initial", "baseline", "saturation", "recovery",
	} {
		t.Run(stage, func(t *testing.T) {
			f := newHostRuntimeTestFixture(t, profile.ModeCapacity)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			f.after = func(name string) {
				if name == stage {
					cancel()
				}
			}

			err := runHostRuntime(ctx, f.mode, runtimeTestRunID, f.operations())

			if !errors.Is(err, context.Canceled) ||
				f.cleanupRuns != 1 ||
				slices.Contains(f.calls, "shutdown") ||
				len(f.calls) < 2 ||
				f.calls[len(f.calls)-2] != stage {
				t.Fatalf("cancellation at %s: calls=%v cleanup=%d err=%v",
					stage, f.calls, f.cleanupRuns, err)
			}
		})
	}
}

func TestHostRuntimeOrchestrationProcessExit(t *testing.T) {
	f := newHostRuntimeTestFixture(t, profile.ModeStandard)

	f.after = func(name string) {
		if name == "recovery" {
			close(f.done)
		}
	}

	err := runHostRuntime(context.Background(), f.mode, runtimeTestRunID, f.operations())

	if !errors.Is(err, errHostTerminationProcessExited) ||
		f.cleanupRuns != 1 ||
		slices.Contains(f.calls, "shutdown") {
		t.Fatalf("premature exit: calls=%v cleanup=%d err=%v",
			f.calls, f.cleanupRuns, err)
	}
}

func TestHostRuntimeOrchestrationInvalidBaseline(t *testing.T) {
	f := newHostRuntimeTestFixture(t, profile.ModeCapacity)
	f.baseline = hostCapacityBaseline{}

	err := runHostRuntime(context.Background(), f.mode, runtimeTestRunID, f.operations())

	want := []string{"listener", "announce", "initial", "baseline", "cleanup"}

	if !errors.Is(err, errInvalidHostCapacityEvidence) ||
		!slices.Equal(f.calls, want) ||
		f.cleanupRuns != 1 {
		t.Fatalf("invalid baseline: calls=%v cleanup=%d err=%v",
			f.calls, f.cleanupRuns, err)
	}
}

func TestHostRuntimeOrchestrationInvalidDependencies(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*hostRuntimeOperations)
	}{
		{"missing completion signal", func(o *hostRuntimeOperations) { o.done = nil }},
		{"missing listener", func(o *hostRuntimeOperations) { o.waitForListener = nil }},
		{"missing announcement", func(o *hostRuntimeOperations) { o.announceGuest = nil }},
		{"missing initial readiness", func(o *hostRuntimeOperations) { o.waitForInitialConnectivity = nil }},
		{"missing baseline", func(o *hostRuntimeOperations) { o.waitForCapacityBaseline = nil }},
		{"missing saturation", func(o *hostRuntimeOperations) { o.waitForCapacitySaturation = nil }},
		{"missing recovery", func(o *hostRuntimeOperations) { o.waitForRecovery = nil }},
		{"missing shutdown", func(o *hostRuntimeOperations) { o.shutdown = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHostRuntimeTestFixture(t, profile.ModeCapacity)
			ops := f.operations()
			tc.mutate(&ops)

			err := runHostRuntime(context.Background(), f.mode, runtimeTestRunID, ops)

			if err == nil ||
				!slices.Equal(f.calls, []string{"cleanup"}) ||
				f.cleanupRuns != 1 {
				t.Fatalf("invalid dependency: calls=%v cleanup=%d err=%v",
					f.calls, f.cleanupRuns, err)
			}
		})
	}
}

func TestHostRuntimeOrchestrationInvalidIdentity(t *testing.T) {
	for _, runID := range []string{"", "invalid", "00000000000000000000000000000000"} {
		t.Run(runID, func(t *testing.T) {
			f := newHostRuntimeTestFixture(t, profile.ModeStandard)

			err := runHostRuntime(context.Background(), f.mode, runID, f.operations())

			if err == nil ||
				!slices.Equal(f.calls, []string{"cleanup"}) {
				t.Fatalf("invalid identity: calls=%v err=%v", f.calls, err)
			}
		})
	}
}

func TestHostRuntimeOrchestrationCancelledBeforeStart(t *testing.T) {
	f := newHostRuntimeTestFixture(t, profile.ModeStandard)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := runHostRuntime(ctx, f.mode, runtimeTestRunID, f.operations())

	if !errors.Is(err, context.Canceled) ||
		!slices.Equal(f.calls, []string{"cleanup"}) {
		t.Fatalf("cancelled runtime: calls=%v err=%v", f.calls, err)
	}
}
