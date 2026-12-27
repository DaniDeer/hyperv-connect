package evidence_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

func TestEvidenceProcessExitHelper(t *testing.T) {
	if len(os.Args) < 2 ||
		os.Args[len(os.Args)-1] != "hvc-evidence-exit-helper" {
		return
	}

	// A successful subprocess exit must not establish readiness.
}

func TestWaitForSnapshotOwnedProcessExit(t *testing.T) {
	directory := t.TempDir()

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	outputPath := filepath.Join(directory, "process.log")

	output, err := os.Create(outputPath) // #nosec G304 -- Test-owned temporary process output.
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
			"-test.run=^TestEvidenceProcessExitHelper$",
			"--",
			"hvc-evidence-exit-helper",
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

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	err = evidence.WaitForSnapshot(
		ctx,
		owned.Done(),
		filepath.Join(directory, "pending.jsonl"),
		func(_ evidence.Snapshot) (bool, error) {
			return false, nil
		},
	)

	if !errors.Is(err, evidence.ErrObservedProcessExited) {
		t.Fatalf(
			"observation error = %v, want %v",
			err,
			evidence.ErrObservedProcessExited,
		)
	}

	result, err := owned.Wait(ctx)
	if err != nil {
		t.Fatalf("Wait() failed: %v", err)
	}

	if result.Code != 0 || !result.Successful {
		t.Fatalf("unexpected subprocess exit result: %+v", result)
	}
}
