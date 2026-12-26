package process_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

func TestProcessInterruptHelper(t *testing.T) {
	if len(os.Args) < 2 ||
		os.Args[len(os.Args)-1] != "hvc-interrupt-helper" {
		return
	}

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
	)
	defer stop()

	if _, err := fmt.Fprintln(os.Stdout, "interrupt-ready"); err != nil {
		t.Fatal(err)
	}

	select {
	case <-ctx.Done():
		if _, err := fmt.Fprintln(os.Stdout, "interrupt-observed"); err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("cooperative interrupt not received")
	}
}

func TestProcessInterruptGraceful(t *testing.T) {
	switch runtime.GOOS {
	case "linux":
	case "windows":
		if os.Getenv("HVC_TEST_NATIVE_CONSOLE") != "1" {
			t.Skip("requires explicit native Windows console qualification")
		}
	default:
		t.Skip("platform not qualified for cooperative interruption")
	}

	directory := t.TempDir()

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	outputPath := filepath.Join(directory, "interrupt.log")

	output, err := os.Create(outputPath) // #nosec G304 -- Test-owned temporary output path.
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := output.Close(); err != nil {
			t.Error(err)
		}
	})

	owned, err := process.Start(process.Spec{
		Executable: executable,
		Arguments: []string{
			"-test.run=^TestProcessInterruptHelper$",
			"--",
			"hvc-interrupt-helper",
		},
		WorkingDirectory: directory,
		Output:           output,
	})
	if err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	t.Cleanup(func() {
		if err := owned.Kill(); err != nil {
			t.Error(err)
		}

		ctx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if _, err := owned.Wait(ctx); err != nil {
			t.Error(err)
		}
	})

	readinessCtx, cancelReadiness := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancelReadiness()

	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	ready := false

	for !ready {
		select {
		case <-readinessCtx.Done():
			t.Fatal("interrupt helper readiness timeout")
		case <-owned.Done():
			t.Fatal("interrupt helper exited before interrupt")
		case <-ticker.C:
			data, err := os.ReadFile(outputPath) // #nosec G304 -- Test-owned temporary output path.
			if err != nil {
				t.Fatal(err)
			}

			ready = strings.Contains(
				string(data),
				"interrupt-ready",
			)
		}
	}

	if err := owned.RequestInterrupt(); err != nil {
		t.Fatalf("RequestInterrupt() failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	result, err := owned.Wait(ctx)
	if err != nil {
		t.Fatalf("Wait() failed: %v", err)
	}

	if result.Code != 0 || !result.Successful {
		t.Fatalf("unexpected cooperative exit: %+v", result)
	}

	data, err := os.ReadFile(outputPath) // #nosec G304 -- Test-owned temporary output path.
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(data), "interrupt-observed") {
		t.Fatal("missing cooperative interrupt evidence")
	}

	if err := owned.RequestInterrupt(); !errors.Is(
		err,
		process.ErrProcessUnavailable,
	) {
		t.Fatalf(
			"completed process interrupt error = %v, want %v",
			err,
			process.ErrProcessUnavailable,
		)
	}
}

func TestProcessInterruptUnavailable(t *testing.T) {
	var zero process.Process

	for _, owned := range []*process.Process{
		nil,
		&zero,
	} {
		if err := owned.RequestInterrupt(); !errors.Is(
			err,
			process.ErrProcessUnavailable,
		) {
			t.Errorf(
				"RequestInterrupt() error = %v, want %v",
				err,
				process.ErrProcessUnavailable,
			)
		}
	}
}
