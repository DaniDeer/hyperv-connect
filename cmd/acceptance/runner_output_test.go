package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/cli"
)

// commandWriterFunc adapts a deterministic write function for command tests.
type commandWriterFunc func([]byte) (int, error)

func (write commandWriterFunc) Write(data []byte) (int, error) {
	return write(data)
}

func TestRunHelpOutputFailure(t *testing.T) {
	tests := []struct {
		name   string
		stdout io.Writer
	}{
		{
			name: "write failure",
			stdout: commandWriterFunc(func(_ []byte) (int, error) {
				return 0, errors.New("sensitive underlying writer failure")
			}),
		},
		{
			name: "short write",
			stdout: commandWriterFunc(func(data []byte) (int, error) {
				return len(data) - 1, nil
			}),
		},
		{
			name: "missing output writer",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stderr bytes.Buffer

			got := run(
				context.Background(),
				[]string{"--help"},
				test.stdout,
				&stderr,
				unexpectedExecutionDependencies(t),
			)

			if got != 1 {
				t.Errorf("run() exit code = %d, want 1", got)
			}

			const want = "acceptance help output failed\n"

			if stderr.String() != want {
				t.Error("run() did not write canonical help failure diagnostics")
			}
		})
	}
}

func TestRunInvocationDiagnosticFailure(t *testing.T) {
	tests := []struct {
		name  string
		write commandWriterFunc
	}{
		{
			name: "write failure",
			write: func(_ []byte) (int, error) {
				return 0, errors.New("sensitive underlying writer failure")
			},
		},
		{
			name: "short write",
			write: func(data []byte) (int, error) {
				return len(data) - 1, nil
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout bytes.Buffer

			calls := 0

			stderr := commandWriterFunc(func(data []byte) (int, error) {
				calls++

				const want = "invalid acceptance command line\n"

				if string(data) != want {
					t.Error("run() attempted noncanonical diagnostics")
				}

				return test.write(data)
			})

			got := run(
				context.Background(),
				[]string{"sensitive-invalid-command"},
				&stdout,
				stderr,
				unexpectedExecutionDependencies(t),
			)

			if got != 1 {
				t.Errorf("run() exit code = %d, want 1", got)
			}

			if calls != 1 {
				t.Errorf("diagnostic write calls = %d, want 1", calls)
			}

			if stdout.Len() != 0 {
				t.Error("run() wrote unexpected standard output")
			}
		})
	}
}

func TestRunHelpIndependentOfExecution(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var stdout bytes.Buffer
	var stderr bytes.Buffer

	want, err := cli.Help("")
	if err != nil {
		t.Fatalf("Help() returned an unexpected error: %v", err)
	}

	got := run(
		ctx,
		[]string{"--help"},
		&stdout,
		&stderr,
		commandDependencies{},
	)

	if got != 0 {
		t.Errorf("run() exit code = %d, want 0", got)
	}

	if stdout.String() != want {
		t.Error("run() did not write the canonical help output")
	}

	if stderr.Len() != 0 {
		t.Error("run() wrote unexpected failure diagnostics")
	}
}
