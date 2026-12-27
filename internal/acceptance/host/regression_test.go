package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/artifact"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

type regressionTestProcess struct {
	done      chan struct{}
	wait      func(context.Context) (process.ExitResult, error)
	interrupt func() error
	kill      func() error
}

func (p *regressionTestProcess) Done() <-chan struct{} {
	return p.done
}

func (p *regressionTestProcess) Wait(
	ctx context.Context,
) (process.ExitResult, error) {
	return p.wait(ctx)
}

func (p *regressionTestProcess) RequestInterrupt() error {
	return p.interrupt()
}

func (p *regressionTestProcess) Kill() error {
	return p.kill()
}

func regressionTestOutput(t *testing.T) *os.File {
	t.Helper()

	output, err := os.CreateTemp(t.TempDir(), "regression-")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = output.Close()
	})

	return output
}

func regressionTestCompleted(
	t *testing.T,
	result process.ExitResult,
) *regressionTestProcess {
	t.Helper()

	done := make(chan struct{})
	close(done)

	return &regressionTestProcess{
		done: done,
		wait: func(context.Context) (process.ExitResult, error) {
			return result, nil
		},
		interrupt: func() error {
			t.Error("completed regression was interrupted")
			return nil
		},
		kill: func() error {
			t.Error("completed regression was killed")
			return nil
		},
	}
}

func TestHostRegressionExecutionValid(t *testing.T) {
	directory := t.TempDir()
	output := regressionTestOutput(t)

	names := []string{
		"hyperv-connect-host.test.exe",
		"hyperv-connect-gateway.test.exe",
		"hyperv-connect-dependencylog.test.exe",
	}

	timeouts := []string{
		"120s",
		"180s",
		"120s",
	}

	observationLimits := []time.Duration{
		135 * time.Second,
		195 * time.Second,
		135 * time.Second,
	}

	var operations []string

	started := 0

	result, err := runHostRegressionsWith(
		context.Background(),
		directory,
		output,
		func(filename string) error {
			operations = append(
				operations,
				"verify:"+filename,
			)
			return nil
		},
		func(spec process.Spec) (hostRegressionProcess, error) {
			index := started
			if index >= len(names) {
				t.Fatal("unexpected regression process acquisition")
			}

			started++

			name := names[index]

			operations = append(operations, "start:"+name)

			if spec.Executable != filepath.Join(directory, name) {
				t.Fatalf("unexpected executable: %q", spec.Executable)
			}

			if spec.WorkingDirectory != directory ||
				spec.Output != output {
				t.Fatal("regression process lost acquisition identity")
			}

			expected := []string{
				"-test.v",
				"-test.count=1",
				"-test.timeout=" + timeouts[index],
			}

			if !reflect.DeepEqual(spec.Arguments, expected) {
				t.Fatalf(
					"arguments = %v, want %v",
					spec.Arguments,
					expected,
				)
			}

			done := make(chan struct{})

			return &regressionTestProcess{
				done: done,
				wait: func(ctx context.Context) (
					process.ExitResult, error,
				) {
					operations = append(
						operations,
						"wait:"+name,
					)

					deadline, ok := ctx.Deadline()
					if !ok {
						t.Fatal("unbounded regression observation")
					}

					remaining := time.Until(deadline)
					limit := observationLimits[index]

					if remaining <= 0 ||
						remaining > limit ||
						remaining < limit-5*time.Second {
						t.Fatalf(
							"observation duration = %v, limit = %v",
							remaining,
							limit,
						)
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
		t.Fatalf("regression result = %+v, %v", result, err)
	}

	var expectedOperations []string

	for _, name := range names {
		expectedOperations = append(
			expectedOperations,
			"verify:"+name,
			"start:"+name,
			"wait:"+name,
		)
	}

	if !reflect.DeepEqual(operations, expectedOperations) {
		t.Fatalf(
			"operations = %v, want %v",
			operations,
			expectedOperations,
		)
	}

	if _, err := output.Stat(); err != nil {
		t.Fatalf("borrowed regression output released: %v", err)
	}
}

func TestHostRegressionExecutionRevalidationFailure(t *testing.T) {
	failure := errors.New("test artifact revalidation failed")

	started := 0
	verified := 0

	result, err := runHostRegressionsWith(
		context.Background(),
		t.TempDir(),
		regressionTestOutput(t),
		func(string) error {
			verified++

			if verified == 2 {
				return failure
			}

			return nil
		},
		func(process.Spec) (hostRegressionProcess, error) {
			started++

			return regressionTestCompleted(
				t,
				process.ExitResult{
					Code:       0,
					Successful: true,
				},
			), nil
		},
	)

	if !errors.Is(err, failure) || result != (hostRegressionResult{}) {
		t.Fatalf("regression failure = %+v, %v", result, err)
	}

	if verified != 2 || started != 1 {
		t.Fatalf(
			"verified=%d, started=%d",
			verified,
			started,
		)
	}
}

func TestHostRegressionExecutionStartFailure(t *testing.T) {
	failure := errors.New("test regression acquisition failed")

	started := 0

	result, err := runHostRegressionsWith(
		context.Background(),
		t.TempDir(),
		regressionTestOutput(t),
		func(string) error {
			return nil
		},
		func(process.Spec) (hostRegressionProcess, error) {
			started++
			return nil, failure
		},
	)

	if !errors.Is(err, failure) || result != (hostRegressionResult{}) {
		t.Fatalf("regression failure = %+v, %v", result, err)
	}

	if started != 1 {
		t.Fatalf("unexpected process acquisitions: %d", started)
	}
}

func TestHostRegressionExecutionUnsuccessfulExit(t *testing.T) {
	for _, exit := range []process.ExitResult{
		{Code: 1, Successful: false},
		{Code: 0, Successful: false},
		{Code: 1, Successful: true},
	} {
		started := 0

		result, err := runHostRegressionsWith(
			context.Background(),
			t.TempDir(),
			regressionTestOutput(t),
			func(string) error {
				return nil
			},
			func(process.Spec) (hostRegressionProcess, error) {
				started++

				return regressionTestCompleted(t, exit), nil
			},
		)

		if !errors.Is(err, errHostRegressionUnsuccessful) ||
			result != (hostRegressionResult{}) {
			t.Fatalf("exit %+v accepted: %+v, %v", exit, result, err)
		}

		if started != 1 {
			t.Fatalf("regression continued after exit failure")
		}
	}
}

func TestHostRegressionExecutionCancellationCleanup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan struct{})

	var operations []string
	waits := 0

	owned := &regressionTestProcess{
		done: done,
		wait: func(waitContext context.Context) (
			process.ExitResult, error,
		) {
			waits++

			switch waits {
			case 1:
				operations = append(operations, "wait")
				cancel()

				return process.ExitResult{}, waitContext.Err()

			case 2:
				operations = append(operations, "cleanup-wait")

				if waitContext.Err() != nil {
					t.Fatal("cleanup inherited acceptance cancellation")
				}

				deadline, ok := waitContext.Deadline()
				if !ok ||
					time.Until(deadline) > 10*time.Second {
					t.Fatal("invalid cleanup observation deadline")
				}

				if !reflect.DeepEqual(
					operations,
					[]string{"wait", "interrupt", "cleanup-wait"},
				) {
					t.Fatalf("unexpected cleanup order: %v", operations)
				}

				close(done)

				return process.ExitResult{
					Code:       1,
					Successful: false,
				}, nil

			default:
				t.Fatal("unexpected regression wait")
				return process.ExitResult{}, nil
			}
		},
		interrupt: func() error {
			operations = append(operations, "interrupt")
			return nil
		},
		kill: func() error {
			t.Fatal("gracefully completing regression was killed")
			return nil
		},
	}

	starts := 0

	result, err := runHostRegressionsWith(
		ctx,
		t.TempDir(),
		regressionTestOutput(t),
		func(string) error {
			return nil
		},
		func(process.Spec) (hostRegressionProcess, error) {
			starts++
			return owned, nil
		},
	)

	if !errors.Is(err, context.Canceled) ||
		result != (hostRegressionResult{}) {
		t.Fatalf("cancelled regression = %+v, %v", result, err)
	}

	if starts != 1 || waits != 2 {
		t.Fatalf("starts=%d, waits=%d", starts, waits)
	}

	select {
	case <-done:
	default:
		t.Fatal("cancelled regression was not cleaned up")
	}
}

func TestHostRegressionExecutionDeadlineCleanup(t *testing.T) {
	done := make(chan struct{})

	var operations []string
	waits := 0

	owned := &regressionTestProcess{
		done: done,
		wait: func(ctx context.Context) (
			process.ExitResult, error,
		) {
			waits++

			operations = append(operations, "wait")

			switch waits {
			case 1, 2:
				return process.ExitResult{}, context.DeadlineExceeded

			case 3:
				deadline, ok := ctx.Deadline()
				if !ok ||
					time.Until(deadline) > 5*time.Second {
					t.Fatal("invalid forced cleanup deadline")
				}

				return process.ExitResult{
					Code:       1,
					Successful: false,
				}, nil

			default:
				t.Fatal("unexpected wait operation")
				return process.ExitResult{}, nil
			}
		},
		interrupt: func() error {
			operations = append(operations, "interrupt")
			return nil
		},
		kill: func() error {
			operations = append(operations, "kill")
			close(done)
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

	if !errors.Is(err, context.DeadlineExceeded) ||
		result != (hostRegressionResult{}) {
		t.Fatalf("expired regression = %+v, %v", result, err)
	}

	expected := []string{
		"wait",
		"interrupt",
		"wait",
		"kill",
		"wait",
	}

	if !reflect.DeepEqual(operations, expected) {
		t.Fatalf(
			"cleanup operations = %v, want %v",
			operations,
			expected,
		)
	}
}

func TestHostRegressionExecutionInvalidDependencies(t *testing.T) {
	directory := t.TempDir()
	output := regressionTestOutput(t)

	revalidate := func(string) error {
		t.Error("invalid regression dependencies allowed revalidation")
		return nil
	}

	start := func(process.Spec) (hostRegressionProcess, error) {
		t.Error("invalid regression dependencies allowed acquisition")
		return nil, nil
	}

	for _, tc := range []struct {
		name      string
		ctx       context.Context
		directory string
		output    *os.File
		verify    func(string) error
		start     hostRegressionStarter
	}{
		{
			"nil context",
			nil, directory, output, revalidate, start,
		},
		{
			"relative directory",
			context.Background(), ".", output, revalidate, start,
		},
		{
			"nil output",
			context.Background(), directory, nil, revalidate, start,
		},
		{
			"nil revalidation",
			context.Background(), directory, output, nil, start,
		},
		{
			"nil starter",
			context.Background(), directory, output, revalidate, nil,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := runHostRegressionsWith(
				tc.ctx,
				tc.directory,
				tc.output,
				tc.verify,
				tc.start,
			)

			if err == nil || result != (hostRegressionResult{}) {
				t.Fatalf("invalid dependencies accepted: %+v, %v", result, err)
			}
		})
	}
}

func TestHostRegressionExecutionInvalidArtifact(t *testing.T) {
	result, err := runHostRegressions(
		context.Background(),
		artifact.VerifiedHostArtifacts{},
		regressionTestOutput(t),
	)

	if err == nil || result != (hostRegressionResult{}) {
		t.Fatalf("invalid artifact accepted: %+v, %v", result, err)
	}
}

func TestHostRegressionExecutionCancelledBeforeLaunch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	result, err := runHostRegressionsWith(
		ctx,
		t.TempDir(),
		regressionTestOutput(t),
		func(string) error {
			t.Error("cancelled regression allowed revalidation")
			return nil
		},
		func(process.Spec) (hostRegressionProcess, error) {
			t.Error("cancelled regression allowed acquisition")
			return nil, nil
		},
	)

	if !errors.Is(err, context.Canceled) ||
		result != (hostRegressionResult{}) {
		t.Fatalf("cancelled regression = %+v, %v", result, err)
	}
}
