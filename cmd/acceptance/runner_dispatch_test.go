package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

// loadDispatchProfile decodes a qualified public example profile.
// Only an in-memory copy is modified to select the acceptance mode.
func loadDispatchProfile(
	t *testing.T,
	role profile.Role,
	mode profile.Mode,
) profile.Profile {
	t.Helper()

	baseDirectory, err := filepath.Abs(
		filepath.Join("..", "..", "tests", "acceptance"),
	)
	if err != nil {
		t.Fatalf("resolve example profile directory: %v", err)
	}

	path := filepath.Join(
		baseDirectory,
		string(role)+"-profile.example.yaml",
	)

	// #nosec G304 -- Reads a repository-owned example profile selected by fixed test roles.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read example profile: %v", err)
	}

	matches := 0

	for _, candidate := range []string{
		"mode: standard",
		"mode: capacity",
	} {
		matches += bytes.Count(data, []byte(candidate))
	}

	if matches != 1 {
		t.Fatal("example profile has an unexpected mode declaration")
	}

	for _, candidate := range []string{
		"mode: standard",
		"mode: capacity",
	} {
		data = bytes.Replace(
			data,
			[]byte(candidate),
			[]byte("mode: "+string(mode)),
			1,
		)
	}

	loaded, err := profile.Decode(
		bytes.NewReader(data),
		baseDirectory,
		role,
	)
	if err != nil {
		t.Fatalf("decode example profile: %v", err)
	}

	if loaded.Role() != role {
		t.Fatal("example profile returned an unexpected role")
	}

	if loaded.Mode() != mode {
		t.Fatal("example profile returned an unexpected mode")
	}

	return loaded
}

func TestRunTypedRoleDispatch(t *testing.T) {
	tests := []struct {
		name       string
		role       profile.Role
		mode       profile.Mode
		handlerErr error
	}{
		{
			name: "host standard",
			role: profile.Role("host"),
			mode: profile.Mode("standard"),
		},
		{
			name: "host capacity",
			role: profile.Role("host"),
			mode: profile.Mode("capacity"),
		},
		{
			name: "guest standard",
			role: profile.Role("guest"),
			mode: profile.Mode("standard"),
		},
		{
			name: "guest capacity",
			role: profile.Role("guest"),
			mode: profile.Mode("capacity"),
		},
		{
			name: "verify standard",
			role: profile.Role("verify"),
			mode: profile.Mode("standard"),
		},
		{
			name: "verify capacity",
			role: profile.Role("verify"),
			mode: profile.Mode("capacity"),
		},
		{
			name:       "host failure",
			role:       profile.Role("host"),
			mode:       profile.Mode("standard"),
			handlerErr: errors.New("sensitive host runtime failure"),
		},
		{
			name:       "guest failure",
			role:       profile.Role("guest"),
			mode:       profile.Mode("capacity"),
			handlerErr: errors.New("sensitive guest runtime failure"),
		},
		{
			name: "verify failure with profile sentinel",
			role: profile.Role("verify"),
			mode: profile.Mode("standard"),
			handlerErr: fmt.Errorf(
				"sensitive verification data: %w",
				profile.ErrInvalidProfile,
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			var stdout bytes.Buffer
			var stderr bytes.Buffer

			loaded := loadDispatchProfile(
				t,
				test.role,
				test.mode,
			)

			loadCalls := 0
			handlerCalls := 0

			deps := unexpectedExecutionDependencies(t)

			deps.loadProfile = func(
				path string,
				role profile.Role,
			) (profile.Profile, error) {
				loadCalls++

				if path != "private/profile.yaml" {
					t.Error("profile loader received an unexpected path")
				}

				if role != test.role {
					t.Error("profile loader received an unexpected role")
				}

				return loaded, nil
			}

			observeHandler := func(
				actualContext context.Context,
				mode profile.Mode,
				actualSettings any,
				expectedSettings any,
			) error {
				handlerCalls++

				if loadCalls != 1 {
					t.Error("handler invoked before profile loading completed")
				}

				if actualContext != ctx {
					t.Error("handler received an unexpected execution context")
				}

				if mode != test.mode {
					t.Error("handler received an unexpected acceptance mode")
				}

				if !reflect.DeepEqual(actualSettings, expectedSettings) {
					t.Error("handler received unexpected typed settings")
				}

				return test.handlerErr
			}

			switch test.role {
			case profile.Role("host"):
				want, ok := loaded.Host()
				if !ok {
					t.Fatal("example profile has no host settings")
				}

				deps.host = func(
					actualContext context.Context,
					mode profile.Mode,
					settings profile.HostProfile,
				) error {
					return observeHandler(
						actualContext,
						mode,
						settings,
						want,
					)
				}

			case profile.Role("guest"):
				want, ok := loaded.Guest()
				if !ok {
					t.Fatal("example profile has no guest settings")
				}

				deps.guest = func(
					actualContext context.Context,
					mode profile.Mode,
					settings profile.GuestProfile,
				) error {
					return observeHandler(
						actualContext,
						mode,
						settings,
						want,
					)
				}

			case profile.Role("verify"):
				want, ok := loaded.Verify()
				if !ok {
					t.Fatal("example profile has no verification settings")
				}

				deps.verify = func(
					actualContext context.Context,
					mode profile.Mode,
					settings profile.VerifyProfile,
				) error {
					return observeHandler(
						actualContext,
						mode,
						settings,
						want,
					)
				}

			default:
				t.Fatal("unsupported test role")
			}

			got := run(
				ctx,
				[]string{
					string(test.role),
					"--profile",
					"private/profile.yaml",
				},
				&stdout,
				&stderr,
				deps,
			)

			wantExitCode := 0
			wantDiagnostic := ""

			if test.handlerErr != nil {
				wantExitCode = 1
				wantDiagnostic = "acceptance execution failed\n"
			}

			if got != wantExitCode {
				t.Errorf(
					"run() exit code = %d, want %d",
					got,
					wantExitCode,
				)
			}

			if loadCalls != 1 {
				t.Errorf("profile loader calls = %d, want 1", loadCalls)
			}

			if handlerCalls != 1 {
				t.Errorf("execution handler calls = %d, want 1", handlerCalls)
			}

			if stdout.Len() != 0 {
				t.Error("run() wrote unexpected standard output")
			}

			if stderr.String() != wantDiagnostic {
				t.Error("run() wrote noncanonical execution diagnostics")
			}
		})
	}
}

func TestRunInconsistentProfile(t *testing.T) {
	tests := []struct {
		name         string
		expectedRole profile.Role
		returnedRole profile.Role
	}{
		{
			name:         "zero profile",
			expectedRole: profile.Role("host"),
		},
		{
			name:         "host command receiving guest profile",
			expectedRole: profile.Role("host"),
			returnedRole: profile.Role("guest"),
		},
		{
			name:         "guest command receiving verify profile",
			expectedRole: profile.Role("guest"),
			returnedRole: profile.Role("verify"),
		},
		{
			name:         "verify command receiving host profile",
			expectedRole: profile.Role("verify"),
			returnedRole: profile.Role("host"),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout bytes.Buffer
			var stderr bytes.Buffer
			var loaded profile.Profile

			if test.returnedRole != "" {
				loaded = loadDispatchProfile(
					t,
					test.returnedRole,
					profile.Mode("standard"),
				)
			}

			calls := 0

			deps := unexpectedExecutionDependencies(t)

			deps.loadProfile = func(
				_ string,
				role profile.Role,
			) (profile.Profile, error) {
				calls++

				if role != test.expectedRole {
					t.Error("profile loader received an unexpected role")
				}

				return loaded, nil
			}

			got := run(
				context.Background(),
				[]string{
					string(test.expectedRole),
					"--profile",
					"private/profile.yaml",
				},
				&stdout,
				&stderr,
				deps,
			)

			if got != 1 {
				t.Errorf("run() exit code = %d, want 1", got)
			}

			if calls != 1 {
				t.Errorf("profile loader calls = %d, want 1", calls)
			}

			if stdout.Len() != 0 {
				t.Error("run() wrote unexpected standard output")
			}

			const want = "acceptance profile loader returned inconsistent profile\n"

			if stderr.String() != want {
				t.Error("run() wrote noncanonical inconsistent profile diagnostics")
			}
		})
	}
}

func TestRunUnavailableRoleHandler(t *testing.T) {
	for _, role := range []profile.Role{
		profile.Role("host"),
		profile.Role("guest"),
		profile.Role("verify"),
	} {
		t.Run(string(role), func(t *testing.T) {
			var stdout bytes.Buffer
			var stderr bytes.Buffer

			loaded := loadDispatchProfile(
				t,
				role,
				profile.Mode("standard"),
			)

			calls := 0

			deps := unexpectedExecutionDependencies(t)

			deps.loadProfile = func(
				_ string,
				_ profile.Role,
			) (profile.Profile, error) {
				calls++
				return loaded, nil
			}

			switch role {
			case profile.Role("host"):
				deps.host = nil
			case profile.Role("guest"):
				deps.guest = nil
			case profile.Role("verify"):
				deps.verify = nil
			}

			got := run(
				context.Background(),
				[]string{
					string(role),
					"--profile",
					"private/profile.yaml",
				},
				&stdout,
				&stderr,
				deps,
			)

			if got != 1 {
				t.Errorf("run() exit code = %d, want 1", got)
			}

			if calls != 1 {
				t.Errorf("profile loader calls = %d, want 1", calls)
			}

			if stdout.Len() != 0 {
				t.Error("run() wrote unexpected standard output")
			}

			const want = "acceptance execution unavailable\n"

			if stderr.String() != want {
				t.Error("run() wrote noncanonical unavailable handler diagnostics")
			}
		})
	}
}
