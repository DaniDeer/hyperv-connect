package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func nativeHostBoundaryProfilePath(role string) string {
	return filepath.Join(
		"..", "..", "tests", "acceptance",
		role+"-profile.example.yaml",
	)
}

func TestNativeHostCommandDependenciesBoundaryDispatch(t *testing.T) {
	path := nativeHostBoundaryProfilePath("host")

	loaded, err := profile.Load(path, profile.RoleHost)
	if err != nil {
		t.Fatal(err)
	}

	expected, ok := loaded.Host()
	if !ok {
		t.Fatal("missing host settings")
	}

	ctx := t.Context()
	calls := 0

	var stdout, stderr bytes.Buffer

	deps := nativeCommandDependencies(
		os.Stdin, os.Stdout, os.Stderr,
		func(
			observed context.Context,
			mode profile.Mode,
			settings profile.HostProfile,
			input, output, diagnostics *os.File,
		) error {
			calls++

			if observed != ctx ||
				mode != loaded.Mode() ||
				!reflect.DeepEqual(settings, expected) ||
				input != os.Stdin ||
				output != os.Stdout ||
				diagnostics != os.Stderr {
				t.Fatal("host dispatch changed native inputs")
			}

			return nil
		},
		nil,
	)

	code := run(
		ctx,
		[]string{"host", "--profile", path},
		&stdout, &stderr, deps,
	)

	if code != exitSuccess ||
		calls != 1 ||
		stdout.Len() != 0 ||
		stderr.Len() != 0 {
		t.Fatalf("host dispatch: code=%d calls=%d", code, calls)
	}
}

func TestNativeHostCommandDependenciesBoundaryExecutionFailures(
	t *testing.T,
) {
	cases := []struct {
		name       string
		cause      error
		diagnostic string
	}{
		{
			name:       "operational failure",
			cause:      errors.New("private host execution detail"),
			diagnostic: "acceptance execution failed\n",
		},
		{
			name: "cancellation",
			cause: errors.Join(
				errors.New("private detail"),
				context.Canceled,
			),
			diagnostic: "acceptance execution cancelled\n",
		},
		{
			name: "deadline",
			cause: errors.Join(
				errors.New("private detail"),
				context.DeadlineExceeded,
			),
			diagnostic: "acceptance execution deadline exceeded\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			calls := 0

			deps := nativeCommandDependencies(
				nil, nil, nil,
				func(
					context.Context,
					profile.Mode,
					profile.HostProfile,
					*os.File, *os.File, *os.File,
				) error {
					calls++
					return tc.cause
				},
				nil,
			)

			code := run(
				t.Context(),
				[]string{
					"host", "--profile",
					nativeHostBoundaryProfilePath("host"),
				},
				&stdout, &stderr, deps,
			)

			if code != exitExecutionFailure ||
				calls != 1 ||
				stdout.Len() != 0 ||
				stderr.String() != tc.diagnostic {
				t.Fatalf(
					"execution classification: code=%d calls=%d diagnostic=%q",
					code, calls, stderr.String(),
				)
			}
		})
	}
}

func TestNativeHostCommandDependenciesBoundaryRoleMismatch(
	t *testing.T,
) {
	var stdout, stderr bytes.Buffer

	deps := nativeCommandDependencies(
		nil, nil, nil,
		func(
			context.Context,
			profile.Mode,
			profile.HostProfile,
			*os.File, *os.File, *os.File,
		) error {
			t.Fatal("foreign profile invoked host execution")
			return nil
		},
		nil,
	)

	code := run(
		t.Context(),
		[]string{
			"host", "--profile",
			nativeHostBoundaryProfilePath("guest"),
		},
		&stdout, &stderr, deps,
	)

	if code != exitInvocationFailure ||
		stdout.Len() != 0 ||
		stderr.String() != "invalid acceptance profile\n" {
		t.Fatalf("foreign profile: code=%d", code)
	}
}

func TestNativeHostCommandDependenciesBoundaryMissingHostExecutor(
	t *testing.T,
) {
	var stdout, stderr bytes.Buffer

	deps := nativeCommandDependencies(
		nil, nil, nil, nil, nil,
	)

	code := run(
		t.Context(),
		[]string{
			"host", "--profile",
			nativeHostBoundaryProfilePath("host"),
		},
		&stdout, &stderr, deps,
	)

	if code != exitExecutionFailure ||
		stdout.Len() != 0 ||
		stderr.String() != "acceptance execution unavailable\n" {
		t.Fatalf("missing host executor: code=%d", code)
	}
}

func TestNativeHostCommandDependenciesBoundaryCancelled(
	t *testing.T,
) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	var stdout, stderr bytes.Buffer

	deps := nativeCommandDependencies(
		nil, nil, nil,
		func(
			context.Context,
			profile.Mode,
			profile.HostProfile,
			*os.File, *os.File, *os.File,
		) error {
			t.Fatal("cancelled host execution invoked")
			return nil
		},
		nil,
	)

	code := run(
		ctx,
		[]string{
			"host", "--profile",
			nativeHostBoundaryProfilePath("host"),
		},
		&stdout, &stderr, deps,
	)

	if code != exitExecutionFailure ||
		stdout.Len() != 0 ||
		stderr.String() != "acceptance execution cancelled\n" {
		t.Fatalf("cancelled host: code=%d", code)
	}

	stderr.Reset()

	code = run(
		ctx,
		[]string{"host", "--help"},
		&stdout, &stderr, deps,
	)

	if code != exitSuccess ||
		stdout.Len() == 0 ||
		stderr.Len() != 0 {
		t.Fatalf("cancelled static help: code=%d", code)
	}
}

func TestNativeHostCommandDependenciesBoundaryExpiredDeadline(
	t *testing.T,
) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	var stdout, stderr bytes.Buffer

	deps := nativeCommandDependencies(
		nil, nil, nil,
		func(
			context.Context,
			profile.Mode,
			profile.HostProfile,
			*os.File, *os.File, *os.File,
		) error {
			t.Fatal("expired host execution invoked")
			return nil
		},
		nil,
	)

	code := run(
		ctx,
		[]string{
			"host", "--profile",
			nativeHostBoundaryProfilePath("host"),
		},
		&stdout, &stderr, deps,
	)

	if code != exitExecutionFailure ||
		stdout.Len() != 0 ||
		stderr.String() != "acceptance execution deadline exceeded\n" {
		t.Fatalf("expired host: code=%d", code)
	}
}
