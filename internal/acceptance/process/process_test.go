package process_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

// TestProcessHelper is executed directly by the process
// lifecycle regressions as a real child process.
func TestProcessHelper(t *testing.T) {
	args := os.Args

	for i, arg := range args {
		if arg != "--acceptance-process-helper" {
			continue
		}

		if len(args) <= i+1 {
			t.Fatal("missing subprocess mode")
		}

		switch args[i+1] {
		case "success":
			if len(args) != i+4 {
				t.Fatal("unexpected subprocess arguments")
			}

			if args[i+2] != "argument with spaces & symbols" {
				t.Fatal("subprocess argument was modified")
			}

			current, err := os.Stat(".")
			if err != nil {
				t.Fatal(err)
			}

			expected, err := os.Stat(args[i+3]) // #nosec G703 -- Test helper receives the test-owned directory.
			if err != nil {
				t.Fatal(err)
			}

			if !os.SameFile(current, expected) {
				t.Fatal("unexpected subprocess working directory")
			}

			if _, err := fmt.Fprintln(os.Stdout, "acceptance stdout"); err != nil {
				t.Fatal(err)
			}
			if _, err := fmt.Fprintln(os.Stderr, "acceptance stderr"); err != nil {
				t.Fatal(err)
			}

			return

		case "failure":
			os.Exit(7)

		case "running":
			time.Sleep(time.Minute)

			t.Fatal("subprocess was not terminated")

		default:
			t.Fatal("unknown subprocess mode")
		}
	}
}

func processSpecFixture(t *testing.T, mode string) process.Spec {
	t.Helper()

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	directory := t.TempDir()

	output, err := os.CreateTemp(directory, "console-*.log")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := output.Close(); err != nil {
			t.Errorf("release fixture evidence: %v", err)
		}
	})

	return process.Spec{
		Executable: executable,
		Arguments: []string{
			"-test.run=^TestProcessHelper$",
			"--",
			"--acceptance-process-helper",
			mode,
			"argument with spaces & symbols",
			directory,
		},
		WorkingDirectory: directory,
		Output:           output,
	}
}

func startProcessFixture(t *testing.T, spec process.Spec) *process.Process {
	t.Helper()

	owned, err := process.Start(spec)
	if err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	if owned == nil {
		t.Fatal("successful start returned no process")
	}

	t.Cleanup(func() {
		if err := owned.Kill(); err != nil {
			t.Errorf("terminate fixture process: %v", err)
		}

		ctx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if _, err := owned.Wait(ctx); err != nil {
			t.Errorf("observe fixture exit: %v", err)
		}
	})

	if owned.PID() <= 0 {
		t.Error("invalid owned process identifier")
	}

	if owned.Done() == nil {
		t.Fatal("missing process completion channel")
	}

	return owned
}

func TestProcessSuccessfulExit(t *testing.T) {
	spec := processSpecFixture(t, "success")
	owned := startProcessFixture(t, spec)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	result, err := owned.Wait(ctx)
	if err != nil {
		t.Fatalf("Wait() failed: %v", err)
	}

	if result.Code != 0 || !result.Successful {
		t.Errorf("unexpected exit result: %+v", result)
	}

	select {
	case <-owned.Done():
	default:
		t.Error("completion channel was not closed")
	}

	repeated, err := owned.Wait(ctx)
	if err != nil || repeated != result {
		t.Errorf("repeated exit observation = %+v, %v", repeated, err)
	}

	if _, err := spec.Output.Stat(); err != nil {
		t.Fatalf("borrowed evidence handle was closed: %v", err)
	}

	content, err := os.ReadFile(spec.Output.Name())
	if err != nil {
		t.Fatal(err)
	}

	for _, expected := range []string{
		"acceptance stdout",
		"acceptance stderr",
	} {
		if !strings.Contains(string(content), expected) {
			t.Errorf("missing console evidence: %q", expected)
		}
	}
}

func TestProcessUnsuccessfulExit(t *testing.T) {
	owned := startProcessFixture(
		t,
		processSpecFixture(t, "failure"),
	)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	result, err := owned.Wait(ctx)
	if err != nil {
		t.Fatalf("Wait() failed: %v", err)
	}

	if result.Code != 7 || result.Successful {
		t.Errorf("unexpected exit result: %+v", result)
	}
}

func TestProcessCancelledWait(t *testing.T) {
	owned := startProcessFixture(
		t,
		processSpecFixture(t, "running"),
	)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	result, err := owned.Wait(ctx)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("Wait() error = %v, want context cancellation", err)
	}

	if result != (process.ExitResult{}) {
		t.Errorf("unexpected unobserved exit result: %+v", result)
	}

	select {
	case <-owned.Done():
		t.Error("cancelled wait unexpectedly terminated the process")
	default:
	}
}

func TestProcessForcedTermination(t *testing.T) {
	owned := startProcessFixture(
		t,
		processSpecFixture(t, "running"),
	)

	if err := owned.Kill(); err != nil {
		t.Fatalf("Kill() failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	result, err := owned.Wait(ctx)
	if err != nil {
		t.Fatalf("Wait() failed: %v", err)
	}

	if result.Successful {
		t.Errorf("forced termination reported successful exit")
	}

	if err := owned.Kill(); err != nil {
		t.Errorf("repeated termination failed: %v", err)
	}
}

func TestProcessInvalidSpec(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*process.Spec)
	}{
		{
			name: "empty executable",
			mutate: func(spec *process.Spec) {
				spec.Executable = ""
			},
		},
		{
			name: "relative executable",
			mutate: func(spec *process.Spec) {
				spec.Executable = "relative.exe"
			},
		},
		{
			name: "relative working directory",
			mutate: func(spec *process.Spec) {
				spec.WorkingDirectory = "relative"
			},
		},
		{
			name: "missing output",
			mutate: func(spec *process.Spec) {
				spec.Output = nil
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			spec := processSpecFixture(t, "success")
			test.mutate(&spec)

			owned, err := process.Start(spec)

			if !errors.Is(err, process.ErrInvalidSpec) {
				t.Errorf("Start() error = %v, want invalid spec", err)
			}

			if owned != nil {
				t.Error("invalid launch acquired a process")
			}
		})
	}
}

func TestProcessStartFailure(t *testing.T) {
	spec := processSpecFixture(t, "success")

	spec.Executable = filepath.Join(
		spec.WorkingDirectory,
		"missing-executable",
	)

	owned, err := process.Start(spec)

	if !errors.Is(err, process.ErrStartFailed) {
		t.Errorf("Start() error = %v, want start failure", err)
	}

	if owned != nil {
		t.Error("failed launch returned a process")
	}

	if _, err := spec.Output.Stat(); err != nil {
		t.Errorf("failed launch released borrowed evidence: %v", err)
	}
}
