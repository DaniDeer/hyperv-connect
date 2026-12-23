package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func TestRunProfileLoaderRoleSelection(t *testing.T) {
	tests := []struct {
		name string
		args []string
		path string
		role profile.Role
	}{
		{
			name: "host profile",
			args: []string{
				"host",
				"--profile",
				"private/host.yaml",
			},
			path: "private/host.yaml",
			role: profile.Role("host"),
		},
		{
			name: "guest profile",
			args: []string{
				"guest",
				"--profile=private/guest.yaml",
			},
			path: "private/guest.yaml",
			role: profile.Role("guest"),
		},
		{
			name: "verify profile with spaces",
			args: []string{
				"verify",
				"--profile",
				"private evidence/verify.yaml",
			},
			path: "private evidence/verify.yaml",
			role: profile.Role("verify"),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout bytes.Buffer
			var stderr bytes.Buffer

			calls := 0

			deps := unexpectedExecutionDependencies(t)

			deps.loadProfile = func(
				path string,
				role profile.Role,
			) (profile.Profile, error) {
				calls++

				if path != test.path {
					t.Error("profile loader received an unexpected path")
				}

				if role != test.role {
					t.Errorf(
						"profile loader role = %q, want %q",
						role,
						test.role,
					)
				}

				return profile.Profile{}, profile.ErrInvalidProfile
			}

			got := run(
				context.Background(),
				test.args,
				&stdout,
				&stderr,
				deps,
			)

			if got != 2 {
				t.Errorf("run() exit code = %d, want 2", got)
			}

			if calls != 1 {
				t.Errorf("profile loader calls = %d, want 1", calls)
			}

			if stdout.Len() != 0 {
				t.Error("run() wrote unexpected standard output")
			}

			const want = "invalid acceptance profile\n"

			if stderr.String() != want {
				t.Error("run() wrote noncanonical profile diagnostics")
			}
		})
	}
}

func TestRunProfileLoaderFailure(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		exitCode   int
		diagnostic string
	}{
		{
			name:       "invalid profile",
			err:        profile.ErrInvalidProfile,
			exitCode:   2,
			diagnostic: "invalid acceptance profile\n",
		},
		{
			name: "wrapped invalid profile",
			err: fmt.Errorf(
				"sensitive profile data: %w",
				profile.ErrInvalidProfile,
			),
			exitCode:   2,
			diagnostic: "invalid acceptance profile\n",
		},
		{
			name: "unexpected loader failure",
			err: errors.New(
				"sensitive filesystem path and underlying failure",
			),
			exitCode:   1,
			diagnostic: "acceptance profile loading failed\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout bytes.Buffer
			var stderr bytes.Buffer

			calls := 0

			deps := unexpectedExecutionDependencies(t)

			deps.loadProfile = func(
				_ string,
				_ profile.Role,
			) (profile.Profile, error) {
				calls++
				return profile.Profile{}, test.err
			}

			got := run(
				context.Background(),
				[]string{
					"host",
					"--profile",
					"sensitive-profile.yaml",
				},
				&stdout,
				&stderr,
				deps,
			)

			if got != test.exitCode {
				t.Errorf(
					"run() exit code = %d, want %d",
					got,
					test.exitCode,
				)
			}

			if calls != 1 {
				t.Errorf("profile loader calls = %d, want 1", calls)
			}

			if stdout.Len() != 0 {
				t.Error("run() wrote unexpected standard output")
			}

			if stderr.String() != test.diagnostic {
				t.Error("run() wrote noncanonical loader failure diagnostics")
			}
		})
	}
}

func TestRunMissingProfileLoader(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	deps := unexpectedExecutionDependencies(t)
	deps.loadProfile = nil

	got := run(
		context.Background(),
		[]string{"guest", "--profile", "private/guest.yaml"},
		&stdout,
		&stderr,
		deps,
	)

	if got != 1 {
		t.Errorf("run() exit code = %d, want 1", got)
	}

	if stdout.Len() != 0 {
		t.Error("run() wrote unexpected standard output")
	}

	const want = "acceptance profile loader unavailable\n"

	if stderr.String() != want {
		t.Error("run() wrote noncanonical unavailable loader diagnostics")
	}
}

func TestRunCancelledBeforeProfileLoading(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var stdout bytes.Buffer
	var stderr bytes.Buffer

	got := run(
		ctx,
		[]string{"host", "--profile", "private/host.yaml"},
		&stdout,
		&stderr,
		unexpectedExecutionDependencies(t),
	)

	if got != 1 {
		t.Errorf("run() exit code = %d, want 1", got)
	}

	if stdout.Len() != 0 {
		t.Error("run() wrote unexpected standard output")
	}

	const want = "acceptance execution cancelled\n"

	if stderr.String() != want {
		t.Error("run() wrote noncanonical cancellation diagnostics")
	}
}
