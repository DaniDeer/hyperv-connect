package host

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

func TestHostRegressionExecutionUnobservedExit(t *testing.T) {
	done := make(chan struct{})
	waits := 0
	interrupts := 0

	owned := &regressionTestProcess{
		done: done,
		wait: func(context.Context) (process.ExitResult, error) {
			waits++

			return process.ExitResult{
				Code:       0,
				Successful: true,
			}, nil
		},
		interrupt: func() error {
			interrupts++
			close(done)
			return nil
		},
		kill: func() error {
			t.Fatal("completed cleanup unexpectedly escalated")
			return nil
		},
	}

	result, err := runHostRegressionsWith(
		context.Background(),
		t.TempDir(),
		regressionTestOutput(t),
		func(string) error {
			return nil
		},
		func(process.Spec) (hostRegressionProcess, error) {
			return owned, nil
		},
	)

	if !errors.Is(err, errHostRegressionUnobserved) ||
		result != (hostRegressionResult{}) {
		t.Fatalf("unobserved exit accepted: %+v, %v", result, err)
	}

	if waits != 2 || interrupts != 1 {
		t.Fatalf("waits=%d, interrupts=%d", waits, interrupts)
	}
}

func TestHostRegressionExecutionCancellationAfterRevalidation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	result, err := runHostRegressionsWith(
		ctx,
		t.TempDir(),
		regressionTestOutput(t),
		func(string) error {
			cancel()
			return nil
		},
		func(process.Spec) (hostRegressionProcess, error) {
			t.Fatal("process acquired after revalidation cancellation")
			return nil, nil
		},
	)

	if !errors.Is(err, context.Canceled) ||
		result != (hostRegressionResult{}) {
		t.Fatalf("cancelled execution = %+v, %v", result, err)
	}
}

func TestHostRegressionExecutionClosedOutput(t *testing.T) {
	output := regressionTestOutput(t)

	if err := output.Close(); err != nil {
		t.Fatal(err)
	}

	result, err := runHostRegressionsWith(
		context.Background(),
		t.TempDir(),
		output,
		func(string) error {
			t.Fatal("invalid output permitted revalidation")
			return nil
		},
		func(process.Spec) (hostRegressionProcess, error) {
			t.Fatal("invalid output permitted acquisition")
			return nil, nil
		},
	)

	if !errors.Is(err, errHostRegressionUnavailable) ||
		result != (hostRegressionResult{}) {
		t.Fatalf("closed output accepted: %+v, %v", result, err)
	}
}

func TestHostRegressionExecutionParentDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	parentDeadline, _ := ctx.Deadline()

	result, err := runHostRegressionsWith(
		ctx,
		t.TempDir(),
		regressionTestOutput(t),
		func(string) error {
			return nil
		},
		func(process.Spec) (hostRegressionProcess, error) {
			done := make(chan struct{})

			return &regressionTestProcess{
				done: done,
				wait: func(waitContext context.Context) (
					process.ExitResult, error,
				) {
					deadline, ok := waitContext.Deadline()

					if !ok || deadline.After(parentDeadline) {
						t.Fatal("regression extended parent deadline")
					}

					close(done)

					return process.ExitResult{
						Code:       0,
						Successful: true,
					}, nil
				},
				interrupt: func() error {
					t.Fatal("successful regression interrupted")
					return nil
				},
				kill: func() error {
					t.Fatal("successful regression killed")
					return nil
				},
			}, nil
		},
	)

	if err != nil || !result.valid() {
		t.Fatalf("bounded parent regression = %+v, %v", result, err)
	}
}

func TestHostRegressionOwnedProcessHelper(t *testing.T) {
	if len(os.Args) == 0 {
		return
	}

	switch os.Args[len(os.Args)-1] {
	case "hvc-regression-success":
		t.Log("owned regression completed")
	case "hvc-regression-failure":
		t.Fatal("intentional owned regression failure")
	}
}

func TestHostRegressionExecutionRealProcesses(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name      string
		marker    string
		wantError bool
		wantCount int
	}{
		{
			name:      "success",
			marker:    "hvc-regression-success",
			wantCount: 3,
		},
		{
			name:      "failure",
			marker:    "hvc-regression-failure",
			wantError: true,
			wantCount: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := regressionTestOutput(t)
			started := 0

			result, err := runHostRegressionsWith(
				context.Background(),
				t.TempDir(),
				output,
				func(string) error {
					return nil
				},
				func(spec process.Spec) (
					hostRegressionProcess, error,
				) {
					started++

					spec.Executable = executable
					spec.Arguments = []string{
						"-test.run=^TestHostRegressionOwnedProcessHelper$",
						"-test.v",
						"--",
						tc.marker,
					}

					owned, startErr := process.Start(spec)
					if startErr != nil {
						return nil, startErr
					}

					return owned, nil
				},
			)

			if tc.wantError {
				if !errors.Is(err, errHostRegressionUnsuccessful) ||
					result != (hostRegressionResult{}) {
					t.Fatalf(
						"failed real regression accepted: %+v, %v",
						result,
						err,
					)
				}
			} else if err != nil || !result.valid() {
				t.Fatalf("real regressions = %+v, %v", result, err)
			}

			if started != tc.wantCount {
				t.Fatalf(
					"process starts = %d, want %d",
					started,
					tc.wantCount,
				)
			}

			if _, err := output.Stat(); err != nil {
				t.Fatalf("borrowed output released: %v", err)
			}
		})
	}
}
