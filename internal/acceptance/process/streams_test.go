package process_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

func TestProcessStreamChild(t *testing.T) {
	for index, argument := range os.Args {
		if argument != "--acceptance-stream-child" {
			continue
		}

		if len(os.Args) <= index+1 {
			t.Fatal("missing child mode")
		}

		switch os.Args[index+1] {
		case "output":
			if _, err := fmt.Fprint(
				os.Stdout,
				"native stdout",
			); err != nil {
				t.Fatal(err)
			}

			if _, err := fmt.Fprint(
				os.Stderr,
				"native stderr",
			); err != nil {
				t.Fatal(err)
			}

			os.Exit(0)

		case "input":
			data, err := io.ReadAll(
				io.LimitReader(os.Stdin, 128),
			)
			if err != nil {
				t.Fatal(err)
			}

			if _, err := os.Stdout.Write(data); err != nil {
				t.Fatal(err)
			}

			os.Exit(0)

		case "failure":
			os.Exit(7)

		case "running":
			time.Sleep(time.Minute)
			t.Fatal("stream child was not terminated")

		default:
			t.Fatal("unknown child mode")
		}
	}
}

func processStreamsFixture(
	t *testing.T,
	mode string,
) process.StreamSpec {
	t.Helper()

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	return process.StreamSpec{
		Executable: executable,
		Arguments: []string{
			"-test.run=^TestProcessStreamChild$",
			"--",
			"--acceptance-stream-child",
			mode,
		},
		WorkingDirectory: t.TempDir(),
		Stdout:           &bytes.Buffer{},
		Stderr:           &bytes.Buffer{},
		WaitDelay:        5 * time.Second,
	}
}

func startProcessStreamsFixture(
	t *testing.T,
	spec process.StreamSpec,
) *process.Process {
	t.Helper()

	owned, err := process.StartWithStreams(spec)
	if err != nil {
		t.Fatalf("StartWithStreams failed: %v", err)
	}

	if owned == nil {
		t.Fatal("missing acquired process")
	}

	t.Cleanup(func() {
		if err := owned.Kill(); err != nil {
			t.Errorf("terminate owned child: %v", err)
		}

		ctx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if _, err := owned.Wait(ctx); err != nil {
			t.Errorf("observe owned child exit: %v", err)
		}
	})

	if owned.PID() <= 0 || owned.Done() == nil {
		t.Fatal("invalid acquired process")
	}

	return owned
}

func waitProcessStreamsFixture(
	t *testing.T,
	owned *process.Process,
) process.ExitResult {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	result, err := owned.Wait(ctx)
	if err != nil {
		t.Fatalf("observe process exit: %v", err)
	}

	return result
}

func TestProcessStreamsSeparateOutput(t *testing.T) {
	spec := processStreamsFixture(t, "output")

	var stdout, stderr bytes.Buffer

	spec.Stdout = &stdout
	spec.Stderr = &stderr

	owned := startProcessStreamsFixture(t, spec)

	result := waitProcessStreamsFixture(t, owned)

	if !result.Successful || result.Code != 0 {
		t.Fatalf("unexpected process exit: %+v", result)
	}

	if stdout.String() != "native stdout" {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}

	if stderr.String() != "native stderr" {
		t.Fatalf("unexpected stderr: %q", stderr.String())
	}
}

func TestProcessStreamsInput(t *testing.T) {
	spec := processStreamsFixture(t, "input")

	input, err := os.CreateTemp(
		spec.WorkingDirectory,
		"input-*",
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := input.Close(); err != nil {
			t.Errorf("release fixture input: %v", err)
		}
	})

	const expected = "borrowed process input"

	if _, err := input.WriteString(expected); err != nil {
		t.Fatal(err)
	}

	if _, err := input.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer

	spec.Stdin = input
	spec.Stdout = &stdout

	owned := startProcessStreamsFixture(t, spec)

	result := waitProcessStreamsFixture(t, owned)

	if !result.Successful ||
		result.Code != 0 ||
		stdout.String() != expected {
		t.Fatalf(
			"unexpected input exchange: exit=%+v output=%q",
			result,
			stdout.String(),
		)
	}

	if _, err := input.Stat(); err != nil {
		t.Fatalf("borrowed input was released: %v", err)
	}
}

func TestProcessStreamsDisabledInput(t *testing.T) {
	spec := processStreamsFixture(t, "input")

	var stdout bytes.Buffer

	spec.Stdout = &stdout

	owned := startProcessStreamsFixture(t, spec)

	result := waitProcessStreamsFixture(t, owned)

	if !result.Successful || stdout.Len() != 0 {
		t.Fatalf(
			"unexpected disabled input: exit=%+v output=%q",
			result,
			stdout.String(),
		)
	}
}

func TestProcessStreamsBorrowedOutputFiles(t *testing.T) {
	spec := processStreamsFixture(t, "output")

	stdout, err := os.CreateTemp(
		spec.WorkingDirectory,
		"stdout-*",
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := stdout.Close(); err != nil {
			t.Errorf("release stdout: %v", err)
		}
	})

	stderr, err := os.CreateTemp(
		spec.WorkingDirectory,
		"stderr-*",
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := stderr.Close(); err != nil {
			t.Errorf("release stderr: %v", err)
		}
	})

	spec.Stdout = stdout
	spec.Stderr = stderr

	owned := startProcessStreamsFixture(t, spec)

	result := waitProcessStreamsFixture(t, owned)

	if !result.Successful {
		t.Fatalf("unexpected process exit: %+v", result)
	}

	for file, expected := range map[*os.File]string{
		stdout: "native stdout",
		stderr: "native stderr",
	} {
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			t.Fatalf("borrowed output unavailable: %v", err)
		}

		data, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}

		if string(data) != expected {
			t.Fatalf("unexpected file output: %q", data)
		}
	}
}

func TestProcessStreamsUnsuccessfulExit(t *testing.T) {
	spec := processStreamsFixture(t, "failure")

	owned := startProcessStreamsFixture(t, spec)

	result := waitProcessStreamsFixture(t, owned)

	if result.Successful || result.Code != 7 {
		t.Fatalf("unexpected process exit: %+v", result)
	}
}

func TestProcessStreamsCancelledWait(t *testing.T) {
	spec := processStreamsFixture(t, "running")

	owned := startProcessStreamsFixture(t, spec)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	result, err := owned.Wait(ctx)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected wait error: %v", err)
	}

	if result != (process.ExitResult{}) {
		t.Fatalf("unobserved exit result: %+v", result)
	}

	select {
	case <-owned.Done():
		t.Fatal("cancelled wait terminated the process")
	default:
	}
}

func TestProcessStreamsForcedTermination(t *testing.T) {
	spec := processStreamsFixture(t, "running")

	owned := startProcessStreamsFixture(t, spec)

	if err := owned.Kill(); err != nil {
		t.Fatal(err)
	}

	result := waitProcessStreamsFixture(t, owned)

	if result.Successful {
		t.Fatal("forced termination reported successful exit")
	}
}

func TestProcessStreamsStartFailure(t *testing.T) {
	spec := processStreamsFixture(t, "output")

	spec.Executable = filepath.Join(
		spec.WorkingDirectory,
		"missing-executable",
	)

	owned, err := process.StartWithStreams(spec)

	if owned != nil || !errors.Is(err, process.ErrStartFailed) {
		t.Fatalf(
			"unexpected acquisition: process=%v error=%v",
			owned,
			err,
		)
	}
}

func TestProcessStreamsInvalidSpec(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*process.StreamSpec)
	}{
		{
			name: "empty executable",
			mutate: func(spec *process.StreamSpec) {
				spec.Executable = ""
			},
		},
		{
			name: "relative executable",
			mutate: func(spec *process.StreamSpec) {
				spec.Executable = "relative"
			},
		},
		{
			name: "relative working directory",
			mutate: func(spec *process.StreamSpec) {
				spec.WorkingDirectory = "relative"
			},
		},
		{
			name: "invalid argument",
			mutate: func(spec *process.StreamSpec) {
				spec.Arguments = []string{"invalid\x00"}
			},
		},
		{
			name: "missing stdout",
			mutate: func(spec *process.StreamSpec) {
				spec.Stdout = nil
			},
		},
		{
			name: "missing stderr",
			mutate: func(spec *process.StreamSpec) {
				spec.Stderr = nil
			},
		},
		{
			name: "zero wait delay",
			mutate: func(spec *process.StreamSpec) {
				spec.WaitDelay = 0
			},
		},
		{
			name: "negative wait delay",
			mutate: func(spec *process.StreamSpec) {
				spec.WaitDelay = -time.Second
			},
		},
		{
			name: "typed nil stdout",
			mutate: func(spec *process.StreamSpec) {
				var output *bytes.Buffer
				spec.Stdout = output
			},
		},
		{
			name: "typed nil stderr",
			mutate: func(spec *process.StreamSpec) {
				var output *os.File
				spec.Stderr = output
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			spec := processStreamsFixture(t, "output")
			test.mutate(&spec)

			owned, err := process.StartWithStreams(spec)

			if owned != nil ||
				!errors.Is(err, process.ErrInvalidSpec) {
				t.Fatalf(
					"unexpected acquisition: process=%v error=%v",
					owned,
					err,
				)
			}
		})
	}
}
