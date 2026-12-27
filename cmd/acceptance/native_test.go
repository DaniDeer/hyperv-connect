package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func TestNativeCommandDependenciesHostBinding(t *testing.T) {
	ctx := t.Context()
	expected := errors.New("native host execution failed")

	settings := profile.HostProfile{
		ArtifactDirectory: t.TempDir(),
	}

	calls := 0

	deps := nativeCommandDependencies(
		os.Stdin, os.Stdout, os.Stderr,
		func(
			observed context.Context,
			mode profile.Mode,
			loaded profile.HostProfile,
			input *os.File,
			output *os.File,
			diagnostics *os.File,
		) error {
			calls++

			if observed != ctx ||
				mode != profile.ModeCapacity ||
				!reflect.DeepEqual(loaded, settings) ||
				input != os.Stdin ||
				output != os.Stdout ||
				diagnostics != os.Stderr {
				t.Fatal("native command binding changed execution inputs")
			}

			return expected
		},
	)

	if deps.loadProfile == nil ||
		deps.host == nil ||
		deps.guest != nil ||
		deps.verify != nil ||
		calls != 0 {
		t.Fatal("incorrect native dependency binding")
	}

	if err := deps.host(ctx, profile.ModeCapacity, settings); !errors.Is(
		err, expected,
	) || calls != 1 {
		t.Fatalf("native handler: calls=%d err=%v", calls, err)
	}
}

func TestNativeCommandDependenciesMissingExecutor(t *testing.T) {
	deps := nativeCommandDependencies(
		os.Stdin, os.Stdout, os.Stderr, nil,
	)

	if deps.loadProfile == nil ||
		deps.host != nil ||
		deps.guest != nil ||
		deps.verify != nil {
		t.Fatal("missing executor enabled a command handler")
	}
}

func TestNativeCommandDependenciesStaticHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer

	deps := nativeCommandDependencies(
		nil, nil, nil,
		func(
			context.Context,
			profile.Mode,
			profile.HostProfile,
			*os.File,
			*os.File,
			*os.File,
		) error {
			t.Fatal("static help invoked native host execution")
			return nil
		},
	)

	code := run(
		t.Context(),
		[]string{"host", "--help"},
		&stdout,
		&stderr,
		deps,
	)

	if code != exitSuccess || stdout.Len() == 0 || stderr.Len() != 0 {
		t.Fatalf("native static help: exit code=%d", code)
	}
}
