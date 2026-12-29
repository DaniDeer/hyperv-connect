package host

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/shutdown"
)

func TestAcceptanceAuditBoundaryHostShutdownCancellation(t *testing.T) {
	stages := []string{
		"baseline",
		"authorization",
		"guest-ready",
		"accepted-time",
		"active",
		"interrupt",
		"exit",
		"publish-exit",
		"host-stopped",
		"guest-completion",
	}

	for _, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			f := newShutdownCompositionFixture(t)
			f.onStage = func(current string) {
				if current == stage {
					cancel()
				}
			}

			coordinator := f.acquire()
			result, err := coordinator.run(ctx)

			if result != nil ||
				!errors.Is(err, context.Canceled) ||
				coordinator.state.State() != shutdown.HostFailed {
				t.Fatalf("cancelled shutdown accepted: %v", err)
			}

			var want []string

			for _, current := range compositionStages {
				want = append(want, current)
				if current == stage {
					break
				}
			}

			switch stage {
			case "baseline", "authorization", "guest-ready",
				"accepted-time", "active":
				want = append(want, "cleanup-interrupt")
			}

			want = append(want, "cleanup-wait")

			if !slices.Equal(f.calls, want) {
				t.Fatalf("operations = %v, want %v", f.calls, want)
			}

			if _, err := coordinator.run(t.Context()); !errors.Is(
				err, shutdown.ErrInvalidTransition,
			) {
				t.Fatalf("failed shutdown was reusable: %v", err)
			}

			if !slices.Equal(f.calls, want) {
				t.Fatal("terminal run performed further operations")
			}
		})
	}
}

func TestAcceptanceAuditBoundaryHostMissingNativeAdapter(t *testing.T) {
	stages := []string{"input", "output", "instructions"}

	for index, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			var calls []string

			adapters := nativeHostTestAdapters(t, &calls)
			expected := operator.ErrNativeOutputUnavailable

			switch stage {
			case "input":
				expected = operator.ErrNativeInputUnavailable
				adapters.input = func(*os.File) (operator.ByteInput, error) {
					calls = append(calls, stage)
					return nil, nil
				}
			case "output":
				adapters.output = func(*os.File) (operator.LineOutput, error) {
					calls = append(calls, stage)
					return nil, nil
				}
			case "instructions":
				adapters.instructions = func(*os.File) (operator.InstructionOutput, error) {
					calls = append(calls, stage)
					return nil, nil
				}
			}

			operations, err := newNativeHostAcceptanceOperations(
				os.Stdin, os.Stdout, os.Stderr, adapters,
			)

			if operations.valid() || !errors.Is(err, expected) {
				t.Fatalf("missing adapter accepted: %v", err)
			}

			if !slices.Equal(calls, stages[:index+1]) {
				t.Fatalf("unexpected adapter acquisitions: %v", calls)
			}
		})
	}
}

func TestAcceptanceAuditBoundaryHostMissingConnector(t *testing.T) {
	preflight, directory, _ := configurationRevalidationFixture(t)

	var acquired *os.File

	owned, err := startHostConnectorWith(
		preflight,
		directory,
		func(string) error {
			return nil
		},
		func(spec process.Spec) (*process.Process, error) {
			acquired = spec.Output
			return nil, nil
		},
	)

	if owned != nil ||
		!errors.Is(err, errHostLaunchUnavailable) ||
		acquired == nil {
		t.Fatalf("missing connector accepted: %v", err)
	}

	if _, err := acquired.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("acquired console remained open: %v", err)
	}

	if _, err := os.Stat(preflight.evidence.consolePath); err != nil {
		t.Fatalf("console evidence lost: %v", err)
	}
}

func TestAcceptanceAuditBoundaryHostRegressionMissingProcess(t *testing.T) {
	output := regressionTestOutput(t)

	var verified, started int

	result, err := runHostRegressionsWith(
		t.Context(),
		t.TempDir(),
		output,
		func(string) error {
			verified++
			return nil
		},
		func(spec process.Spec) (hostRegressionProcess, error) {
			started++

			if spec.Output != output {
				t.Fatal("borrowed output identity changed")
			}

			return nil, nil
		},
	)

	if result != (hostRegressionResult{}) ||
		!errors.Is(err, errHostRegressionUnavailable) ||
		verified != 1 || started != 1 {
		t.Fatalf("missing regression process accepted: %v", err)
	}

	if _, err := output.Stat(); err != nil {
		t.Fatalf("borrowed regression output closed: %v", err)
	}
}

func TestAcceptanceAuditBoundaryHostRegressionCompletedWaitFailure(t *testing.T) {
	expected := errors.New("regression exit observation failed")
	output := regressionTestOutput(t)

	owned := regressionTestCompleted(
		t, process.ExitResult{Successful: true},
	)

	var waits, starts int

	owned.wait = func(context.Context) (process.ExitResult, error) {
		waits++
		return process.ExitResult{Successful: true}, expected
	}

	result, err := runHostRegressionsWith(
		t.Context(),
		t.TempDir(),
		output,
		func(string) error {
			return nil
		},
		func(process.Spec) (hostRegressionProcess, error) {
			starts++
			return owned, nil
		},
	)

	if result != (hostRegressionResult{}) ||
		!errors.Is(err, expected) ||
		waits != 1 || starts != 1 {
		t.Fatalf("failed exit observation accepted: %v", err)
	}

	if _, err := output.Stat(); err != nil {
		t.Fatalf("borrowed regression output closed: %v", err)
	}
}

func TestAcceptanceAuditBoundaryHostCapacityEvidence(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	cases := []struct {
		name  string
		index int
		value string
	}{
		{
			"invalid-timestamp",
			10,
			strings.Replace(
				capacityTestRejection(10, 1, "tcp", "capacity"),
				capacityTestTime(10).Format(time.RFC3339Nano),
				"invalid",
				1,
			),
		},
		{
			"missing-protocol",
			10,
			capacityTestEvent(10, 1, "flow.rejected", `,"reason":"capacity"`),
		},
		{
			"missing-reason",
			10,
			capacityTestEvent(10, 1, "flow.rejected", `,"protocol":"tcp"`),
		},
		{
			"missing-outcome",
			13,
			capacityTestEvent(13, 1, "flow.closed", `,"protocol":"tcp"`),
		},
		{
			"success-at-saturation",
			13,
			capacityTestFlow(12, 1, "tcp", "success"),
		},
		{
			"duplicate-success-time",
			15,
			capacityTestFlow(13, 1, "tcp", "success"),
		},
		{
			"late-udp-rejection",
			14,
			capacityTestRejection(14, 1, "udp", "capacity"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			records := capacityTestTimeline()[:capacityTestReadmissionEnd]
			records[tc.index] = tc.value

			result, err := evaluateHostCapacity(
				capacityTestSnapshot(t, records),
				baseline,
				capacityTestTime(17),
			)

			if !errors.Is(err, errInvalidHostCapacityEvidence) ||
				result != (hostCapacityReadiness{}) {
				t.Fatalf("invalid capacity evidence accepted: %+v, %v", result, err)
			}
		})
	}
}
