package acceptance_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/cli"
)

// buildNativeAcceptanceExecutable builds the actual executable under test.
func buildNativeAcceptanceExecutable(t *testing.T) string {
	t.Helper()

	repositoryRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}

	name := "hyperv-connect-acceptance"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}

	executable := filepath.Join(t.TempDir(), name)

	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	// #nosec G204 -- Builds the test-owned executable using fixed Go build arguments.
	command := exec.CommandContext(
		ctx,
		"go",
		"build",
		"-mod=readonly",
		"-trimpath",
		"-o",
		executable,
		"./cmd/acceptance",
	)

	command.Dir = repositoryRoot

	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("build native acceptance executable: %v\n%s", err, output)
	}

	return executable
}

// nativeAcceptanceHelp returns the separately qualified static help contract.
func nativeAcceptanceHelp(t *testing.T, command cli.Command) string {
	t.Helper()

	help, err := cli.Help(command)
	if err != nil {
		t.Fatalf("resolve static help contract: %v", err)
	}

	return help
}

func TestNativeAcceptanceExecutable(t *testing.T) {
	executable := buildNativeAcceptanceExecutable(t)

	workingDirectory := t.TempDir()

	fixtureDirectory := filepath.Join(
		workingDirectory,
		"profiles with spaces",
	)

	if err := os.Mkdir(fixtureDirectory, 0o700); err != nil {
		t.Fatalf("create profile fixture directory: %v", err)
	}

	roles := []string{"host", "guest", "verify"}

	profiles := make(map[string]string, len(roles))

	for _, role := range roles {
		name := role + "-profile.example.yaml"

		// #nosec G304 -- Reads repository-owned fixtures selected by the fixed role list.
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read public profile example: %v", err)
		}

		destination := filepath.Join(fixtureDirectory, name)

		// #nosec G703 -- Writes a fixed fixture name inside the isolated test directory.
		if err := os.WriteFile(destination, data, 0o600); err != nil {
			t.Fatalf("create isolated profile fixture: %v", err)
		}

		profiles[role] = filepath.Join(
			"profiles with spaces",
			name,
		)
	}

	invalidProfile := filepath.Join(
		"profiles with spaces",
		"sensitive-invalid-profile.yaml",
	)

	if err := os.WriteFile(
		filepath.Join(workingDirectory, invalidProfile),
		[]byte("sensitive-invalid-profile: ["),
		0o600,
	); err != nil {
		t.Fatalf("create invalid profile fixture: %v", err)
	}

	type testCase struct {
		name     string
		args     []string
		exitCode int
		stdout   string
		stderr   string
	}

	tests := []testCase{
		{
			name:   "root short help",
			args:   []string{"-h"},
			stdout: nativeAcceptanceHelp(t, ""),
		},
		{
			name:   "root long help",
			args:   []string{"--help"},
			stdout: nativeAcceptanceHelp(t, ""),
		},
		{
			name:     "missing command",
			exitCode: 2,
			stderr:   "invalid acceptance command line\n",
		},
		{
			name:     "unknown command",
			args:     []string{"sensitive-invalid-command"},
			exitCode: 2,
			stderr:   "invalid acceptance command line\n",
		},
		{
			name:     "missing profile option",
			args:     []string{"host"},
			exitCode: 2,
			stderr:   "invalid acceptance command line\n",
		},
		{
			name: "unexpected argument",
			args: []string{
				"host",
				"--profile",
				profiles["host"],
				"sensitive-extra-argument",
			},
			exitCode: 2,
			stderr:   "invalid acceptance command line\n",
		},
		{
			name: "missing profile file",
			args: []string{
				"verify",
				"--profile",
				"nonexistent-private-profile.yaml",
			},
			exitCode: 2,
			stderr:   "invalid acceptance profile\n",
		},
		{
			name: "malformed profile",
			args: []string{
				"guest",
				"--profile",
				invalidProfile,
			},
			exitCode: 2,
			stderr:   "invalid acceptance profile\n",
		},
	}

	for _, role := range roles {
		help := nativeAcceptanceHelp(t, cli.Command(role))

		executionName := role + " unavailable execution"
		executionDiagnostic := "acceptance execution unavailable\n"

		// Native host and guest handlers are bound and reject this
		// isolated execution environment. Verify remains unbound.
		if role == "host" || role == "guest" {
			executionName = role + " rejected execution"
			executionDiagnostic = "acceptance execution failed\n"
		}

		tests = append(tests,
			testCase{
				name:   role + " short help",
				args:   []string{role, "-h"},
				stdout: help,
			},
			testCase{
				name:   role + " long help",
				args:   []string{role, "--help"},
				stdout: help,
			},
			testCase{
				name: executionName,
				args: []string{
					role,
					"--profile",
					profiles[role],
				},
				exitCode: 1,
				stderr:   executionDiagnostic,
			},
			testCase{
				name: role + " profile equals form",
				args: []string{
					role,
					"--profile=" + profiles[role],
				},
				exitCode: 1,
				stderr:   executionDiagnostic,
			},
		)

		for _, otherRole := range roles {
			if role == otherRole {
				continue
			}

			tests = append(tests, testCase{
				name: role + " command with " + otherRole + " profile",
				args: []string{
					role,
					"--profile",
					profiles[otherRole],
				},
				exitCode: 2,
				stderr:   "invalid acceptance profile\n",
			})
		}
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(
				t.Context(),
				10*time.Second,
			)
			defer cancel()

			var stdout bytes.Buffer
			var stderr bytes.Buffer

			// #nosec G204 -- Runs the test-owned executable with deterministic test arguments.
			command := exec.CommandContext(
				ctx,
				executable,
				test.args...,
			)

			command.Dir = workingDirectory
			command.Stdout = &stdout
			command.Stderr = &stderr

			err := command.Run()

			if ctx.Err() != nil {
				t.Fatalf("native acceptance process timed out: %v", ctx.Err())
			}

			exitCode := 0

			if err != nil {
				var exitErr *exec.ExitError

				if !errors.As(err, &exitErr) {
					t.Fatalf("execute native acceptance command: %v", err)
				}

				exitCode = exitErr.ExitCode()
			}

			if exitCode != test.exitCode {
				t.Errorf(
					"process exit code = %d, want %d",
					exitCode,
					test.exitCode,
				)
			}

			if stdout.String() != test.stdout {
				t.Error("process returned noncanonical standard output")
			}

			if stderr.String() != test.stderr {
				t.Error("process returned noncanonical standard error")
			}
		})
	}

	t.Run("no unexpected runtime artifacts", func(t *testing.T) {
		entries, err := os.ReadDir(workingDirectory)
		if err != nil {
			t.Fatalf("inspect isolated working directory: %v", err)
		}

		if len(entries) != 1 ||
			entries[0].Name() != filepath.Base(fixtureDirectory) ||
			!entries[0].IsDir() {
			t.Error("execution created unexpected runtime artifacts")
		}

		fixtures, err := os.ReadDir(fixtureDirectory)
		if err != nil {
			t.Fatalf("inspect profile fixture directory: %v", err)
		}

		if len(fixtures) != len(roles)+1 {
			t.Error("execution created unexpected profile-relative artifacts")
		}
	})
}
