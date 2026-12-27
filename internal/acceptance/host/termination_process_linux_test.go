//go:build linux

package host

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

const terminationProcessReady = "termination.fixture.ready\n"

func TestHostTerminationProcessFixture(t *testing.T) {
	for _, argument := range os.Args {
		if argument != "--host-termination-fixture" {
			continue
		}

		interrupt := make(chan os.Signal, 1)

		signal.Notify(interrupt, os.Interrupt)
		defer signal.Stop(interrupt)

		if _, err := fmt.Fprint(
			os.Stdout,
			terminationProcessReady,
		); err != nil {
			t.Fatal(err)
		}

		select {
		case <-interrupt:
			return

		case <-time.After(20 * time.Second):
			t.Fatal("fixture did not receive cooperative interrupt")
		}
	}
}

func waitForTerminationProcessReady(
	t *testing.T,
	ctx context.Context,
	owned *hostProcess,
) {
	t.Helper()

	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	var buffer [len(terminationProcessReady)]byte

	for {
		count, err := owned.console.ReadAt(buffer[:], 0)

		if err != nil && !errors.Is(err, io.EOF) {
			t.Fatal(err)
		}

		if count == len(buffer) &&
			bytes.Equal(buffer[:], []byte(terminationProcessReady)) {
			return
		}

		select {
		case <-owned.process.Done():
			t.Fatal("termination fixture exited before readiness")

		case <-ctx.Done():
			t.Fatal("termination fixture readiness deadline")

		case <-ticker.C:
		}
	}
}

func TestHostTerminationRealCooperativeProcess(t *testing.T) {
	directory := t.TempDir()

	console, err := os.CreateTemp(directory, "termination-console-*")
	if err != nil {
		t.Fatal(err)
	}

	executable, err := os.Executable()
	if err != nil {
		_ = console.Close()
		t.Fatal(err)
	}

	ownedProcess, err := process.Start(process.Spec{
		Executable: executable,
		Arguments: []string{
			"-test.run=^TestHostTerminationProcessFixture$",
			"--",
			"--host-termination-fixture",
		},
		WorkingDirectory: directory,
		Output:           console,
	})

	if err != nil {
		_ = console.Close()
		t.Fatal(err)
	}

	owned := &hostProcess{
		process: ownedProcess,
		console: console,
	}

	registerHostLaunchCleanup(t, owned)

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	waitForTerminationProcessReady(t, ctx, owned)

	termination, err := newHostTermination(owned)
	if err != nil {
		t.Fatal(err)
	}

	if err := termination.request(ctx); err != nil {
		t.Fatal(err)
	}

	result, err := termination.waitForExit(ctx)

	if err != nil || !result.Successful || result.Code != 0 {
		t.Fatalf("real cooperative process exit = %+v, %v", result, err)
	}

	select {
	case <-ownedProcess.Done():
	default:
		t.Fatal("real process exit was not observed")
	}

	if _, err := console.Stat(); err == nil {
		t.Fatal("successful exit retained console evidence handle")
	}

	if _, err := os.Stat(console.Name()); err != nil {
		t.Fatalf("successful exit removed console evidence: %v", err)
	}
}
