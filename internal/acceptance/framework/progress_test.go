package framework

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestOperationProgressTransitions(t *testing.T) {
	t.Parallel()

	progress := newOperationProgress(context.Background())

	initial := progress.snapshot()

	if initial.State != StateRunning || initial.Closed {
		t.Fatal("unexpected initial progress state")
	}

	observation := WaitObservation{
		Message:  "Waiting for connection",
		Deadline: time.Now().Add(time.Hour),
	}

	if err := progress.Wait(observation); err != nil {
		t.Fatalf("valid wait transition rejected: %v", err)
	}

	waiting := progress.snapshot()

	if waiting.State != StateWaiting {
		t.Fatalf("unexpected waiting state: %s", waiting.State)
	}

	if waiting.Observation != observation {
		t.Fatal("declared wait observation changed")
	}

	if err := progress.Resume(); err != nil {
		t.Fatalf("valid resume transition rejected: %v", err)
	}

	resumed := progress.snapshot()

	if resumed.State != StateRunning {
		t.Fatalf("unexpected resumed state: %s", resumed.State)
	}

	if resumed.Observation != (WaitObservation{}) {
		t.Fatal("resumed operation retained stale wait observation")
	}

	if err := progress.finish(nil); err != nil {
		t.Fatalf("valid operation completion rejected: %v", err)
	}

	if !progress.snapshot().Closed {
		t.Fatal("completed progress instance remains active")
	}
}

func TestOperationProgressViolation(t *testing.T) {
	t.Parallel()

	progress := newOperationProgress(context.Background())

	if err := progress.Resume(); !errors.Is(
		err,
		ErrInvalidProgress,
	) {
		t.Fatalf("invalid resume not rejected: %v", err)
	}

	if progress.snapshot().State != StateRunning {
		t.Fatal("invalid transition changed operation state")
	}

	if err := progress.finish(nil); !errors.Is(
		err,
		ErrInvalidProgress,
	) {
		t.Fatalf("ignored progress violation lost: %v", err)
	}
}

func TestProgressOperationExecution(t *testing.T) {
	t.Parallel()

	calls := 0

	plan := sequencePlan(
		Step{
			ID:    "operation",
			Title: "Observed operation",
			Operation: func(
				ctx context.Context,
				progress Progress,
			) error {
				calls++

				if progress == nil {
					t.Error("operation did not receive progress")
					return errors.New("missing progress")
				}

				if err := progress.Wait(WaitObservation{
					Message: "Waiting for technical dependency",
				}); err != nil {
					return err
				}

				return progress.Resume()
			},
		},
	)

	result := runSequential(
		context.Background(),
		plan,
		executeOperation,
	)

	if result.State != StatePassed || result.Err() != nil {
		t.Fatalf(
			"valid observed operation failed: %s, %v",
			result.State,
			result.Err(),
		)
	}

	if calls != 1 {
		t.Fatalf("unexpected operation count: %d", calls)
	}

	requireSequenceStates(t, result.Steps,
		"operation:passed",
	)
}

func TestProgressOperationFailure(t *testing.T) {
	t.Parallel()

	failure := errors.New("technical wait failed")

	calls := 0

	plan := sequencePlan(
		Step{
			ID:    "operation",
			Title: "Failing observed operation",
			Operation: func(
				ctx context.Context,
				progress Progress,
			) error {
				calls++

				if err := progress.Wait(WaitObservation{
					Message: "Waiting for technical dependency",
				}); err != nil {
					return err
				}

				return failure
			},
		},
		sequenceSkip("optional"),
	)

	result := runSequential(
		context.Background(),
		plan,
		executeOperation,
	)

	if result.State != StateFailed {
		t.Fatalf("unexpected failure state: %s", result.State)
	}

	if !errors.Is(result.Err(), failure) {
		t.Fatal("original technical failure lost")
	}

	if calls != 1 {
		t.Fatalf("unexpected invocation count: %d", calls)
	}

	requireSequenceStates(t, result.Steps,
		"operation:failed",
		"optional:not-run",
	)
}

func TestProgressCompletionRequiresResume(t *testing.T) {
	t.Parallel()

	calls := 0

	step := Step{
		ID:    "operation",
		Title: "Incomplete wait lifecycle",
		Operation: func(
			ctx context.Context,
			progress Progress,
		) error {
			calls++

			if err := progress.Wait(WaitObservation{
				Message: "Waiting for dependency",
			}); err != nil {
				t.Errorf("valid wait rejected: %v", err)
				return err
			}

			return nil
		},
	}

	result := runSequential(
		context.Background(),
		sequencePlan(step),
		executeOperation,
	)

	if calls != 1 {
		t.Fatal("operation not executed")
	}

	if result.State != StateFailed {
		t.Fatalf("incomplete wait accepted: %s", result.State)
	}

	if !errors.Is(result.Err(), ErrInvalidProgress) {
		t.Fatal("incomplete lifecycle error lost")
	}
}

func TestProgressClosed(t *testing.T) {
	t.Parallel()

	progress := newOperationProgress(context.Background())

	if err := progress.finish(nil); err != nil {
		t.Fatalf("successful completion rejected: %v", err)
	}

	before := progress.snapshot()

	if !before.Closed {
		t.Fatal("progress instance not closed")
	}

	if err := progress.Wait(WaitObservation{
		Message: "Late observation",
	}); !errors.Is(err, ErrProgressClosed) {
		t.Fatalf("late observation not rejected: %v", err)
	}

	if err := progress.Resume(); !errors.Is(
		err,
		ErrProgressClosed,
	) {
		t.Fatalf("late resume not rejected: %v", err)
	}

	if after := progress.snapshot(); after != before {
		t.Fatal("late progress call changed completed snapshot")
	}
}

func TestProgressControls(t *testing.T) {
	t.Parallel()

	progress := newOperationProgress(context.Background())

	if err := progress.Wait(WaitObservation{}); !errors.Is(
		err,
		ErrInvalidProgress,
	) {
		t.Fatalf("empty wait observation accepted: %v", err)
	}

	if err := progress.Resume(); !errors.Is(
		err,
		ErrInvalidProgress,
	) {
		t.Fatalf("resume without wait accepted: %v", err)
	}

	if progress.snapshot().State != StateRunning {
		t.Fatal("invalid observation changed operation state")
	}
}
