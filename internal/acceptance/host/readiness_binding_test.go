package host

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

func TestHostReadinessOwnedProcessBinding(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	directory := t.TempDir()

	output, err := os.CreateTemp(directory, "owned-console-*.log")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := output.Close(); err != nil {
			t.Error(err)
		}
	})

	child, err := process.Start(process.Spec{
		Executable:       executable,
		Arguments:        []string{"-test.run=^$"},
		WorkingDirectory: directory,
		Output:           output,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if _, err := child.Wait(ctx); err != nil {
			if killErr := child.Kill(); killErr != nil {
				t.Error(killErr)
			}

			reap, stop := context.WithTimeout(context.Background(), 5*time.Second)
			defer stop()

			if _, waitErr := child.Wait(reap); waitErr != nil {
				t.Error(waitErr)
			}

			t.Error(err)
		}
	})

	owned := &hostProcess{
		process: child,
		console: output,
	}

	observer, err := newHostReadinessObserver(owned)
	if err != nil {
		t.Fatalf("newHostReadinessObserver() failed: %v", err)
	}

	if observer.path != output.Name() ||
		observer.done != child.Done() ||
		observer.now == nil {
		t.Fatal("observer not bound to owned process and console evidence")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	if _, err := child.Wait(ctx); err != nil {
		t.Fatal(err)
	}

	if err := observer.waitForListener(ctx); !errors.Is(
		err,
		evidence.ErrObservedProcessExited,
	) {
		t.Fatalf("completed subprocess observation error = %v", err)
	}
}

func TestHostReadinessBaselineNotPublishedAfterExit(t *testing.T) {
	observer := readinessTestObserver(
		t,
		capacityTestTimeline()[:capacityTestBaselineEnd],
		capacityTestTime(9),
	)

	done := make(chan struct{})
	close(done)

	observer.done = done

	baseline, err := observer.waitForCapacityBaseline(t.Context())

	if !errors.Is(err, evidence.ErrObservedProcessExited) {
		t.Fatalf("baseline observation error = %v", err)
	}

	if baseline != (hostCapacityBaseline{}) {
		t.Fatal("baseline published after process exit")
	}
}
