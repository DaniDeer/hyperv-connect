package main

import (
	"bytes"
	"context"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/cli"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

// unexpectedExecutionDependencies detects any unexpected loading or dispatch.
func unexpectedExecutionDependencies(t *testing.T) commandDependencies {
	t.Helper()

	return commandDependencies{
		loadProfile: func(
			_ string,
			_ profile.Role,
		) (profile.Profile, error) {
			t.Error("profile loader must not be invoked")
			return profile.Profile{}, nil
		},
		host: func(
			_ context.Context,
			_ profile.Mode,
			_ profile.HostProfile,
		) error {
			t.Error("host handler must not be invoked")
			return nil
		},
		guest: func(
			_ context.Context,
			_ profile.Mode,
			_ profile.GuestProfile,
		) error {
			t.Error("guest handler must not be invoked")
			return nil
		},
		verify: func(
			_ context.Context,
			_ profile.Mode,
			_ profile.VerifyProfile,
		) error {
			t.Error("verify handler must not be invoked")
			return nil
		},
	}
}

func TestRunStaticHelp(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		command cli.Command
	}{
		{
			name: "root short help",
			args: []string{"-h"},
		},
		{
			name: "root long help",
			args: []string{"--help"},
		},
		{
			name:    "host short help",
			args:    []string{"host", "-h"},
			command: cli.CommandHost,
		},
		{
			name:    "host long help",
			args:    []string{"host", "--help"},
			command: cli.CommandHost,
		},
		{
			name:    "guest short help",
			args:    []string{"guest", "-h"},
			command: cli.CommandGuest,
		},
		{
			name:    "guest long help",
			args:    []string{"guest", "--help"},
			command: cli.CommandGuest,
		},
		{
			name:    "verify short help",
			args:    []string{"verify", "-h"},
			command: cli.CommandVerify,
		},
		{
			name:    "verify long help",
			args:    []string{"verify", "--help"},
			command: cli.CommandVerify,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout bytes.Buffer
			var stderr bytes.Buffer

			want, err := cli.Help(test.command)
			if err != nil {
				t.Fatalf("Help() returned an unexpected error: %v", err)
			}

			got := run(
				context.Background(),
				test.args,
				&stdout,
				&stderr,
				unexpectedExecutionDependencies(t),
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
		})
	}
}

func TestRunInvalidInvocation(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{
			name: "missing command",
		},
		{
			name: "unknown command",
			args: []string{"sensitive-command-value"},
		},
		{
			name: "missing profile",
			args: []string{"host"},
		},
		{
			name: "missing profile path",
			args: []string{"guest", "--profile"},
		},
		{
			name: "unexpected option",
			args: []string{
				"verify",
				"--sensitive-option",
				"sensitive-option-value",
			},
		},
		{
			name: "help with execution arguments",
			args: []string{
				"host",
				"--help",
				"--profile",
				"sensitive-profile.yaml",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout bytes.Buffer
			var stderr bytes.Buffer

			got := run(
				context.Background(),
				test.args,
				&stdout,
				&stderr,
				unexpectedExecutionDependencies(t),
			)

			if got != 2 {
				t.Errorf("run() exit code = %d, want 2", got)
			}

			if stdout.Len() != 0 {
				t.Error("run() wrote unexpected standard output")
			}

			const want = "invalid acceptance command line\n"

			if stderr.String() != want {
				t.Error("run() did not write canonical invocation diagnostics")
			}
		})
	}
}
