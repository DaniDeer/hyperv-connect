package evidence

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWaitForSnapshotReady(t *testing.T) {
	for _, readyAfter := range []int{1, 3} {
		ctx, cancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)

		done := make(chan struct{})
		reads := 0
		evaluations := 0

		err := waitForSnapshotWith(
			ctx,
			done,
			func() (Snapshot, error) {
				reads++

				return Snapshot{
					complete: []byte("record\n"),
				}, nil
			},
			func(snapshot Snapshot) (bool, error) {
				evaluations++

				if string(snapshot.complete) != "record\n" {
					t.Fatal("snapshot content changed")
				}

				return evaluations == readyAfter, nil
			},
			time.Millisecond,
		)

		cancel()

		if err != nil {
			t.Fatalf("observation failed: %v", err)
		}

		if reads != readyAfter || evaluations != readyAfter {
			t.Fatalf(
				"reads = %d, evaluations = %d, want %d",
				reads,
				evaluations,
				readyAfter,
			)
		}
	}
}

func TestWaitForSnapshotProcessExited(t *testing.T) {
	for _, stage := range []string{
		"before read",
		"during read",
		"during evaluation",
	} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(
				context.Background(),
				5*time.Second,
			)
			defer cancel()

			done := make(chan struct{})

			if stage == "before read" {
				close(done)
			}

			err := waitForSnapshotWith(
				ctx,
				done,
				func() (Snapshot, error) {
					if stage == "before read" {
						t.Fatal("dead process evidence read")
					}

					if stage == "during read" {
						close(done)
					}

					return Snapshot{}, nil
				},
				func(_ Snapshot) (bool, error) {
					if stage != "during evaluation" {
						t.Fatal("dead process evidence evaluated")
					}

					close(done)
					return true, nil
				},
				time.Millisecond,
			)

			if !errors.Is(err, ErrObservedProcessExited) {
				t.Fatalf(
					"error = %v, want %v",
					err,
					ErrObservedProcessExited,
				)
			}
		})
	}
}

func TestWaitForSnapshotCancellation(t *testing.T) {
	for _, stage := range []string{
		"before read",
		"during read",
		"during evaluation",
	} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(
				context.Background(),
				5*time.Second,
			)
			defer cancel()

			if stage == "before read" {
				cancel()
			}

			err := waitForSnapshotWith(
				ctx,
				make(chan struct{}),
				func() (Snapshot, error) {
					if stage == "before read" {
						t.Fatal("cancelled observation read evidence")
					}

					if stage == "during read" {
						cancel()
					}

					return Snapshot{}, nil
				},
				func(_ Snapshot) (bool, error) {
					if stage != "during evaluation" {
						t.Fatal("cancelled observation evaluated evidence")
					}

					cancel()

					return true, nil
				},
				time.Millisecond,
			)

			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want cancellation", err)
			}
		})
	}
}

func TestWaitForSnapshotDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		25*time.Millisecond,
	)
	defer cancel()

	err := waitForSnapshotWith(
		ctx,
		make(chan struct{}),
		func() (Snapshot, error) {
			return Snapshot{}, nil
		},
		func(_ Snapshot) (bool, error) {
			return false, nil
		},
		time.Hour,
	)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want deadline exceeded", err)
	}
}

func TestWaitForSnapshotOperationFailure(t *testing.T) {
	for _, stage := range []string{"read", "evaluate"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(
				context.Background(),
				5*time.Second,
			)
			defer cancel()

			synthetic := errors.New("synthetic observation failure")

			err := waitForSnapshotWith(
				ctx,
				make(chan struct{}),
				func() (Snapshot, error) {
					if stage == "read" {
						return Snapshot{}, synthetic
					}

					return Snapshot{}, nil
				},
				func(_ Snapshot) (bool, error) {
					if stage == "read" {
						t.Fatal("failed snapshot evaluated")
					}

					return false, synthetic
				},
				time.Millisecond,
			)

			if !errors.Is(err, synthetic) {
				t.Fatalf("error = %v, want %v", err, synthetic)
			}
		})
	}
}

func TestWaitForSnapshotInvalid(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	done := make(chan struct{})

	read := func() (Snapshot, error) {
		t.Fatal("invalid observation read evidence")
		return Snapshot{}, nil
	}

	evaluate := func(_ Snapshot) (bool, error) {
		t.Fatal("invalid observation evaluated evidence")
		return false, nil
	}

	tests := []struct {
		name     string
		ctx      context.Context
		done     <-chan struct{}
		read     func() (Snapshot, error)
		evaluate func(Snapshot) (bool, error)
		interval time.Duration
	}{
		{
			"missing context",
			nil, done, read, evaluate, time.Millisecond,
		},
		{
			"missing deadline",
			context.Background(), done, read, evaluate, time.Millisecond,
		},
		{
			"missing process",
			ctx, nil, read, evaluate, time.Millisecond,
		},
		{
			"missing reader",
			ctx, done, nil, evaluate, time.Millisecond,
		},
		{
			"missing evaluator",
			ctx, done, read, nil, time.Millisecond,
		},
		{
			"invalid interval",
			ctx, done, read, evaluate, 0,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := waitForSnapshotWith(
				test.ctx,
				test.done,
				test.read,
				test.evaluate,
				test.interval,
			)

			if !errors.Is(err, ErrInvalidObservation) {
				t.Errorf(
					"error = %v, want %v",
					err,
					ErrInvalidObservation,
				)
			}
		})
	}
}

func TestWaitForSnapshotLiveEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host.jsonl")

	if err := os.WriteFile(
		path,
		[]byte("{\"msg\":\"host.waiting\"}\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	err := WaitForSnapshot(
		ctx,
		make(chan struct{}),
		path,
		func(snapshot Snapshot) (bool, error) {
			ready := false

			err := snapshot.VisitRecords(func(record Record) error {
				message, ok := record.String("msg")
				ready = ok && message == "host.waiting"

				return nil
			})

			return ready, err
		},
	)

	if err != nil {
		t.Fatalf("live evidence observation failed: %v", err)
	}
}
