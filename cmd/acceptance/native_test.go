package main

import (
	"bytes"
	"context"
	"os"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func TestNativeCommandDependenciesMissingExecutor(t *testing.T) {
	deps := nativeCommandDependencies(
		os.Stdin, os.Stdout, os.Stderr, nil, nil,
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
		nil,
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
