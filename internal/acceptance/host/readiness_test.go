package host

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

func readinessTestObserver(
	t *testing.T,
	records []string,
	now time.Time,
) hostReadinessObserver {
	t.Helper()

	file, err := os.CreateTemp(t.TempDir(), "readiness-*.jsonl")
	if err != nil {
		t.Fatal(err)
	}

	var data string
	if len(records) != 0 {
		data = strings.Join(records, "\n") + "\n"
	}

	_, writeErr := file.WriteString(data)
	closeErr := file.Close()

	if writeErr != nil {
		t.Fatal(writeErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}

	return hostReadinessObserver{
		path: file.Name(),
		done: make(chan struct{}),
		now:  func() time.Time { return now },
	}
}

func TestHostReadinessTimeoutContract(t *testing.T) {
	if hostListenerTimeout != 30*time.Second ||
		hostInitialReadinessTimeout != 300*time.Second ||
		hostCapacityBaselineTimeout != 30*time.Second ||
		hostCapacityEvidenceTimeout != 90*time.Second ||
		hostRecoveryTimeout != 600*time.Second {
		t.Fatal("host readiness timeout contract changed")
	}
}

func TestHostReadinessListener(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	observer := readinessTestObserver(
		t,
		capacityTestTimeline()[:2],
		capacityTestTime(1),
	)

	if err := observer.waitForListener(ctx); err != nil {
		t.Fatalf("waitForListener() failed: %v", err)
	}
}

func TestHostReadinessInitialConnectivity(t *testing.T) {
	for _, capacity := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)

		observer := readinessTestObserver(
			t,
			capacityTestTimeline()[:capacityTestBaselineEnd],
			capacityTestTime(9),
		)

		err := observer.waitForInitialConnectivity(ctx, capacity)
		cancel()

		if err != nil {
			t.Fatalf("initial readiness, capacity=%t: %v", capacity, err)
		}
	}
}

func TestHostReadinessCapacityBaseline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	observer := readinessTestObserver(
		t,
		capacityTestTimeline()[:capacityTestBaselineEnd],
		capacityTestTime(9),
	)

	baseline, err := observer.waitForCapacityBaseline(ctx)
	if err != nil {
		t.Fatalf("waitForCapacityBaseline() failed: %v", err)
	}

	if baseline != capacityTestAcquireBaseline(t) {
		t.Fatal("capacity baseline not preserved")
	}
}

func TestHostReadinessCapacitySaturation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	observer := readinessTestObserver(
		t,
		capacityTestTimeline()[:capacityTestSaturationEnd],
		capacityTestTime(12),
	)

	baseline := capacityTestAcquireBaseline(t)

	if err := observer.waitForCapacitySaturation(ctx, baseline); err != nil {
		t.Fatalf("waitForCapacitySaturation() failed: %v", err)
	}
}

func TestHostReadinessRecovery(t *testing.T) {
	t.Run("standard", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()

		timeline := capacityTestTimeline()

		// Exclude capacity-specific saturation and readmission probes.
		records := append(
			[]string(nil),
			timeline[:capacityTestBaselineEnd]...,
		)

		records = append(records, timeline[19:]...)

		observer := readinessTestObserver(
			t,
			records,
			capacityTestTime(28),
		)

		if err := observer.waitForRecovery(
			ctx,
			false,
			hostCapacityBaseline{},
		); err != nil {
			t.Fatalf("standard recovery failed: %v", err)
		}
	})

	t.Run("capacity", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()

		observer := readinessTestObserver(
			t,
			capacityTestTimeline(),
			capacityTestTime(28),
		)

		if err := observer.waitForRecovery(
			ctx,
			true,
			capacityTestAcquireBaseline(t),
		); err != nil {
			t.Fatalf("capacity recovery failed: %v", err)
		}
	})
}

func TestHostReadinessPending(t *testing.T) {
	tests := []struct {
		name string
		end  int
		now  int
		wait func(context.Context, hostReadinessObserver) error
	}{
		{
			name: "host started without listener",
			end:  1,
			now:  0,
			wait: func(ctx context.Context, observer hostReadinessObserver) error {
				return observer.waitForListener(ctx)
			},
		},
		{
			name: "runtime started without connectivity",
			end:  4,
			now:  3,
			wait: func(ctx context.Context, observer hostReadinessObserver) error {
				return observer.waitForInitialConnectivity(ctx, false)
			},
		},
		{
			name: "missing capacity baseline",
			end:  capacityTestBaselineEnd - 1,
			now:  9,
			wait: func(ctx context.Context, observer hostReadinessObserver) error {
				_, err := observer.waitForCapacityBaseline(ctx)
				return err
			},
		},
		{
			name: "stale capacity saturation",
			end:  capacityTestSaturationEnd,
			now:  28,
			wait: func(ctx context.Context, observer hostReadinessObserver) error {
				return observer.waitForCapacitySaturation(
					ctx,
					capacityTestAcquireBaseline(t),
				)
			},
		},
		{
			name: "missing recovered connectivity",
			end:  26,
			now:  25,
			wait: func(ctx context.Context, observer hostReadinessObserver) error {
				return observer.waitForRecovery(
					ctx,
					false,
					hostCapacityBaseline{},
				)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			observer := readinessTestObserver(
				t,
				capacityTestTimeline()[:tt.end],
				capacityTestTime(tt.now),
			)

			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()

			err := tt.wait(ctx, observer)

			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("pending observation error = %v, want deadline", err)
			}
		})
	}
}

func TestHostReadinessHistoricalEvidence(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	t.Run("listener no longer waiting", func(t *testing.T) {
		observer := readinessTestObserver(
			t,
			capacityTestTimeline()[:4],
			capacityTestTime(3),
		)

		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()

		if err := observer.waitForListener(ctx); !errors.Is(
			err,
			context.DeadlineExceeded,
		) {
			t.Fatalf("historical listener evidence accepted: %v", err)
		}
	})

	t.Run("initial runtime already stopped", func(t *testing.T) {
		observer := readinessTestObserver(
			t,
			capacityTestTimeline()[:24],
			capacityTestTime(23),
		)

		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()

		if err := observer.waitForInitialConnectivity(
			ctx,
			true,
		); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("historical initial readiness accepted: %v", err)
		}
	})

	t.Run("fresh saturation but runtime already stopped", func(t *testing.T) {
		observer := readinessTestObserver(
			t,
			capacityTestTimeline()[:24],
			capacityTestTime(23),
		)

		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()

		if err := observer.waitForCapacitySaturation(
			ctx,
			baseline,
		); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("historical saturation accepted: %v", err)
		}
	})
}

func TestHostReadinessExitedProcess(t *testing.T) {
	observer := readinessTestObserver(
		t,
		capacityTestTimeline()[:2],
		capacityTestTime(1),
	)

	done := make(chan struct{})
	close(done)

	observer.done = done

	err := observer.waitForListener(t.Context())

	if !errors.Is(err, evidence.ErrObservedProcessExited) {
		t.Fatalf("exited process error = %v", err)
	}
}

func TestHostReadinessCancellation(t *testing.T) {
	observer := readinessTestObserver(
		t,
		capacityTestTimeline()[:2],
		capacityTestTime(1),
	)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := observer.waitForListener(ctx); !errors.Is(
		err,
		context.Canceled,
	) {
		t.Fatalf("cancelled observation error = %v", err)
	}
}

func TestHostReadinessMalformedEvidence(t *testing.T) {
	observer := readinessTestObserver(
		t,
		[]string{`{"invalid":}`},
		capacityTestTime(0),
	)

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	if err := observer.waitForListener(ctx); !errors.Is(
		err,
		evidence.ErrInvalidRecord,
	) {
		t.Fatalf("malformed evidence error = %v", err)
	}
}

func TestHostReadinessInvalidObserver(t *testing.T) {
	var observer hostReadinessObserver

	if err := observer.waitForListener(t.Context()); !errors.Is(
		err,
		errInvalidHostReadiness,
	) {
		t.Fatalf("invalid observer error = %v", err)
	}

	for _, owned := range []*hostProcess{nil, {}} {
		_, err := newHostReadinessObserver(owned)

		if !errors.Is(err, errInvalidHostReadiness) {
			t.Fatalf("invalid owned process error = %v", err)
		}
	}

	valid := readinessTestObserver(
		t,
		capacityTestTimeline()[:2],
		capacityTestTime(1),
	)

	if err := valid.waitForRecovery(
		t.Context(),
		true,
		hostCapacityBaseline{},
	); err == nil {
		t.Fatal("capacity recovery accepted without baseline")
	}
}
