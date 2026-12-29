package main

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func nativeVerifyBoundaryProfilePath(role string) string {
	return filepath.Join(
		"..", "..", "tests", "acceptance",
		role+"-profile.example.yaml",
	)
}

func TestNativeVerifyCommandDependenciesBoundaryDispatch(t *testing.T) {
	path := nativeVerifyBoundaryProfilePath("verify")

	loaded, err := profile.Load(path, profile.RoleVerify)
	if err != nil {
		t.Fatal(err)
	}

	expected, ok := loaded.Verify()
	if !ok {
		t.Fatal("missing verification settings")
	}

	ctx := t.Context()
	calls := 0

	var stdout, stderr bytes.Buffer

	deps := bindNativeVerify(
		nativeCommandDependencies(nil, nil, nil, nil, nil),
		func(
			observed context.Context,
			mode profile.Mode,
			settings profile.VerifyProfile,
		) error {
			calls++

			if observed != ctx ||
				mode != loaded.Mode() ||
				settings != expected {
				t.Fatal("verify dispatch changed native inputs")
			}

			return nil
		},
	)

	code := run(
		ctx,
		[]string{"verify", "--profile", path},
		&stdout,
		&stderr,
		deps,
	)

	if code != exitSuccess ||
		calls != 1 ||
		stdout.Len() != 0 ||
		stderr.Len() != 0 {
		t.Fatalf("verify dispatch: code=%d calls=%d", code, calls)
	}
}

func TestNativeVerifyCommandDependenciesBoundaryCapacity(t *testing.T) {
	loaded := loadDispatchProfile(
		t,
		profile.RoleVerify,
		profile.ModeCapacity,
	)

	expected, ok := loaded.Verify()
	if !ok {
		t.Fatal("missing capacity verification settings")
	}

	calls := 0

	var stdout, stderr bytes.Buffer

	deps := bindNativeVerify(
		nativeCommandDependencies(nil, nil, nil, nil, nil),
		func(
			_ context.Context,
			mode profile.Mode,
			settings profile.VerifyProfile,
		) error {
			calls++

			if mode != profile.ModeCapacity || settings != expected {
				t.Fatal("capacity verification settings changed")
			}

			return nil
		},
	)

	deps.loadProfile = func(
		path string,
		role profile.Role,
	) (profile.Profile, error) {
		if path != "capacity.yaml" || role != profile.RoleVerify {
			t.Fatal("incorrect capacity profile acquisition")
		}

		return loaded, nil
	}

	code := run(
		t.Context(),
		[]string{"verify", "--profile=capacity.yaml"},
		&stdout,
		&stderr,
		deps,
	)

	if code != exitSuccess ||
		calls != 1 ||
		stdout.Len() != 0 ||
		stderr.Len() != 0 {
		t.Fatalf("capacity dispatch: code=%d calls=%d", code, calls)
	}
}

func TestNativeVerifyCommandDependenciesBoundaryExecutionFailures(t *testing.T) {
	tests := []struct {
		name       string
		cause      error
		diagnostic string
	}{
		{
			name:       "operational failure",
			cause:      errors.New("private verification detail"),
			diagnostic: "acceptance execution failed\n",
		},
		{
			name: "cancellation",
			cause: errors.Join(
				errors.New("private verification detail"),
				context.Canceled,
			),
			diagnostic: "acceptance execution cancelled\n",
		},
		{
			name: "deadline",
			cause: errors.Join(
				errors.New("private verification detail"),
				context.DeadlineExceeded,
			),
			diagnostic: "acceptance execution deadline exceeded\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			calls := 0

			deps := bindNativeVerify(
				nativeCommandDependencies(nil, nil, nil, nil, nil),
				func(
					context.Context,
					profile.Mode,
					profile.VerifyProfile,
				) error {
					calls++

					return test.cause
				},
			)

			code := run(
				t.Context(),
				[]string{
					"verify", "--profile",
					nativeVerifyBoundaryProfilePath("verify"),
				},
				&stdout,
				&stderr,
				deps,
			)

			if code != exitExecutionFailure ||
				calls != 1 ||
				stdout.Len() != 0 ||
				stderr.String() != test.diagnostic {
				t.Fatalf("verification failure: code=%d calls=%d", code, calls)
			}
		})
	}
}

func TestNativeVerifyCommandDependenciesBoundaryRoleMismatch(t *testing.T) {
	for _, role := range []string{"host", "guest"} {
		t.Run(role, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			deps := bindNativeVerify(
				nativeCommandDependencies(nil, nil, nil, nil, nil),
				func(
					context.Context,
					profile.Mode,
					profile.VerifyProfile,
				) error {
					t.Fatal("foreign profile invoked verification")

					return nil
				},
			)

			code := run(
				t.Context(),
				[]string{
					"verify", "--profile",
					nativeVerifyBoundaryProfilePath(role),
				},
				&stdout,
				&stderr,
				deps,
			)

			if code != exitInvocationFailure ||
				stdout.Len() != 0 ||
				stderr.String() != "invalid acceptance profile\n" {
				t.Fatalf("foreign verification profile: code=%d", code)
			}
		})
	}
}

func TestNativeVerifyCommandDependenciesBoundaryMissingExecutor(t *testing.T) {
	var stdout, stderr bytes.Buffer

	original := bindNativeVerify(
		nativeCommandDependencies(nil, nil, nil, nil, nil),
		func(
			context.Context,
			profile.Mode,
			profile.VerifyProfile,
		) error {
			t.Fatal("removed verification handler invoked")

			return nil
		},
	)

	deps := bindNativeVerify(original, nil)

	if original.verify == nil || deps.verify != nil {
		t.Fatal("verification dependency value ownership changed")
	}

	code := run(
		t.Context(),
		[]string{
			"verify", "--profile",
			nativeVerifyBoundaryProfilePath("verify"),
		},
		&stdout,
		&stderr,
		deps,
	)

	if code != exitExecutionFailure ||
		stdout.Len() != 0 ||
		stderr.String() != "acceptance execution unavailable\n" {
		t.Fatalf("missing verify executor: code=%d", code)
	}
}

func TestNativeVerifyCommandDependenciesBoundaryCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	var stdout, stderr bytes.Buffer

	deps := bindNativeVerify(
		nativeCommandDependencies(nil, nil, nil, nil, nil),
		func(
			context.Context,
			profile.Mode,
			profile.VerifyProfile,
		) error {
			t.Fatal("cancelled verification invoked")

			return nil
		},
	)

	code := run(
		ctx,
		[]string{
			"verify", "--profile",
			nativeVerifyBoundaryProfilePath("verify"),
		},
		&stdout,
		&stderr,
		deps,
	)

	if code != exitExecutionFailure ||
		stdout.Len() != 0 ||
		stderr.String() != "acceptance execution cancelled\n" {
		t.Fatalf("cancelled verification: code=%d", code)
	}

	stderr.Reset()

	code = run(
		ctx,
		[]string{"verify", "--help"},
		&stdout,
		&stderr,
		deps,
	)

	if code != exitSuccess ||
		stdout.Len() == 0 ||
		stderr.Len() != 0 {
		t.Fatalf("cancelled static help: code=%d", code)
	}
}

func TestNativeVerifyCommandDependenciesBoundaryExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	var stdout, stderr bytes.Buffer

	deps := bindNativeVerify(
		nativeCommandDependencies(nil, nil, nil, nil, nil),
		func(
			context.Context,
			profile.Mode,
			profile.VerifyProfile,
		) error {
			t.Fatal("expired verification invoked")

			return nil
		},
	)

	code := run(
		ctx,
		[]string{
			"verify", "--profile",
			nativeVerifyBoundaryProfilePath("verify"),
		},
		&stdout,
		&stderr,
		deps,
	)

	if code != exitExecutionFailure ||
		stdout.Len() != 0 ||
		stderr.String() != "acceptance execution deadline exceeded\n" {
		t.Fatalf("expired verification: code=%d", code)
	}
}

func TestNativeVerifyCommandDependenciesBoundaryCancelledDuringExecution(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var stdout, stderr bytes.Buffer

	calls := 0

	deps := bindNativeVerify(
		nativeCommandDependencies(nil, nil, nil, nil, nil),
		func(
			context.Context,
			profile.Mode,
			profile.VerifyProfile,
		) error {
			calls++
			cancel()

			return nil
		},
	)

	code := run(
		ctx,
		[]string{
			"verify", "--profile",
			nativeVerifyBoundaryProfilePath("verify"),
		},
		&stdout,
		&stderr,
		deps,
	)

	if code != exitExecutionFailure ||
		calls != 1 ||
		stdout.Len() != 0 ||
		stderr.String() != "acceptance execution cancelled\n" {
		t.Fatalf("verification cancellation: code=%d calls=%d", code, calls)
	}
}
