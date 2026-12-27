package host

import (
	"context"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/hostevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/shutdown"
)

func TestHostShutdownCompositionInvalidObservations(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*shutdownCompositionFixture)
		stage  string
	}{
		{
			name: "invalid_baseline",
			mutate: func(f *shutdownCompositionFixture) {
				f.baseline.runtimeID = 3
			},
			stage: "baseline",
		},
		{
			name: "missing_readiness_boundary",
			mutate: func(f *shutdownCompositionFixture) {
				f.accepted = time.Time{}
			},
			stage: "accepted-time",
		},
		{
			name: "different_active_baseline",
			mutate: func(f *shutdownCompositionFixture) {
				f.active.baseline.instanceID = "unrelated-instance"
			},
			stage: "active",
		},
		{
			name: "different_readiness_boundary",
			mutate: func(f *shutdownCompositionFixture) {
				f.active.acceptedAfter = f.accepted.Add(time.Second)
			},
			stage: "active",
		},
		{
			name: "historical_active_evidence",
			mutate: func(f *shutdownCompositionFixture) {
				f.active.timestamp = f.accepted
			},
			stage: "active",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newShutdownCompositionFixture(t)
			tc.mutate(f)

			coordinator := f.acquire()

			result, err := coordinator.run(t.Context())

			if result != nil ||
				!errors.Is(err, errInvalidShutdownEvidence) ||
				coordinator.state.State() != shutdown.HostFailed {
				t.Fatalf("invalid shutdown observation = %v", err)
			}

			var want []string

			for _, stage := range compositionStages {
				want = append(want, stage)

				if stage == tc.stage {
					break
				}
			}

			want = append(
				want,
				"cleanup-interrupt",
				"cleanup-wait",
			)

			if !reflect.DeepEqual(f.calls, want) {
				t.Fatalf("invalid observation calls = %v, want %v", f.calls, want)
			}
		})
	}
}

func TestHostShutdownCompositionMissingVerifiedEvidence(t *testing.T) {
	f := newShutdownCompositionFixture(t)

	operations := f.operations()

	verify := operations.verifyFinal

	operations.verifyFinal = func(
		expected hostevidence.ShutdownExpectation,
	) (hostShutdownVerified, error) {
		if _, err := verify(expected); err != nil {
			return nil, err
		}

		return nil, nil
	}

	coordinator, err := newHostShutdownCoordinator(
		compositionRunID,
		operations,
	)
	if err != nil {
		t.Fatal(err)
	}

	f.coordinator = coordinator

	result, err := coordinator.run(t.Context())

	if result != nil ||
		!errors.Is(err, errInvalidShutdownEvidence) ||
		coordinator.state.State() != shutdown.HostFailed {
		t.Fatalf("missing verified shutdown evidence = %v", err)
	}

	want := []string{
		"baseline",
		"authorization",
		"guest-ready",
		"accepted-time",
		"active",
		"interrupt",
		"exit",
		"verify",
		"cleanup-wait",
	}

	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("missing evidence calls = %v", f.calls)
	}
}

func TestHostShutdownCompositionVerifiedDigestOwnership(t *testing.T) {
	f := newShutdownCompositionFixture(t)

	f.guest.ConsoleSHA256 = strings.Repeat("0", 64)

	operations := f.operations()

	output := operations.output

	emitted := false

	operations.output = func(
		ctx context.Context,
		done <-chan struct{},
		line string,
	) error {
		value, err := receipt.Parse(strings.TrimSuffix(line, "\n"))
		if err != nil {
			t.Fatal(err)
		}

		if value.Kind == receipt.HostStopped {
			emitted = true

			if value.ConsoleSHA256 != hex.EncodeToString(
				f.verified.digest[:],
			) {
				t.Fatal("host completion did not use independently verified digest")
			}
		}

		return output(ctx, done, line)
	}

	coordinator, err := newHostShutdownCoordinator(
		compositionRunID,
		operations,
	)
	if err != nil {
		t.Fatal(err)
	}

	f.coordinator = coordinator

	result, err := coordinator.run(t.Context())

	if result != nil ||
		!emitted ||
		!errors.Is(err, shutdown.ErrInvalidReceipt) ||
		coordinator.state.State() != shutdown.HostFailed {
		t.Fatalf("foreign digest correlation = %v", err)
	}
}

func TestHostShutdownCompositionCancelledBeforeRun(t *testing.T) {
	f := newShutdownCompositionFixture(t)
	coordinator := f.acquire()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	result, err := coordinator.run(ctx)

	if result != nil ||
		!errors.Is(err, context.Canceled) ||
		coordinator.state.State() != shutdown.HostFailed {
		t.Fatalf("cancelled shutdown run = %v", err)
	}

	want := []string{"cleanup-interrupt", "cleanup-wait"}

	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("cancelled run calls = %v, want %v", f.calls, want)
	}
}

func TestHostShutdownCompositionReusedTermination(t *testing.T) {
	f := newShutdownCompositionFixture(t)

	f.termination.interruptAttempted = true

	result, err := newHostShutdownCoordinator(
		compositionRunID,
		f.operations(),
	)

	if result != nil ||
		!errors.Is(err, errHostShutdownCoordinationUnavailable) {
		t.Fatalf("reused termination coordinator = %v", err)
	}

	if len(f.calls) != 0 {
		t.Fatal("invalid coordinator executed shutdown operations")
	}
}
