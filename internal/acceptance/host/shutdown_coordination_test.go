package host

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/hostevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/shutdown"
)

const compositionRunID = "0123456789abcdef0123456789abcdef"

var compositionStages = []string{
	"baseline",
	"authorization",
	"guest-ready",
	"accepted-time",
	"active",
	"interrupt",
	"exit",
	"verify",
	"publish-exit",
	"host-stopped",
	"guest-completion",
	"correlate",
}

type compositionVerifiedEvidence struct {
	digest    [sha256.Size]byte
	correlate func(receipt.Counters) error
}

func (v *compositionVerifiedEvidence) ConsoleDigest() [sha256.Size]byte {
	return v.digest
}

func (v *compositionVerifiedEvidence) CorrelateGuestCounters(
	counters receipt.Counters,
) error {
	return v.correlate(counters)
}

type shutdownCompositionFixture struct {
	t           *testing.T
	coordinator *hostShutdownCoordinator
	termination *hostTermination

	done  chan struct{}
	calls []string

	baseline hostShutdownBaseline
	active   hostShutdownActive
	accepted time.Time

	ready    receipt.Receipt
	guest    receipt.Receipt
	verified *compositionVerifiedEvidence

	reader    *strings.Reader
	readCount int

	failAt     string
	failure    error
	cleanupErr error
	onStage    func(string)
}

func newShutdownCompositionFixture(
	t *testing.T,
) *shutdownCompositionFixture {
	t.Helper()

	baselineTime := time.Date(
		2026, 1, 1, 12, 0, 0, 0, time.UTC,
	)

	f := &shutdownCompositionFixture{
		t:    t,
		done: make(chan struct{}),

		baseline: hostShutdownBaseline{
			instanceID:  "host-instance",
			vmID:        "host-vm",
			runtimeID:   2,
			timestamp:   baselineTime,
			tcpRequests: 7,
			udpRequests: 9,
		},

		accepted: baselineTime.Add(time.Second),

		ready: receipt.Receipt{
			Kind:  receipt.ShutdownReady,
			RunID: compositionRunID,
			Counters: receipt.Counters{
				SentDatagrams:     1,
				ReceivedDatagrams: 1,
				SentBytes:         32,
				ReceivedBytes:     32,
			},
		},

		guest: receipt.Receipt{
			Kind:  receipt.GuestAccepted,
			RunID: compositionRunID,
			Counters: receipt.Counters{
				SentDatagrams:     5,
				ReceivedDatagrams: 5,
				SentBytes:         160,
				ReceivedBytes:     160,
			},
		},

		failure: errors.New("synthetic shutdown composition failure"),
	}

	f.active = hostShutdownActive{
		baseline:      f.baseline,
		acceptedAfter: f.accepted,
		timestamp:     f.accepted.Add(time.Second),
	}

	f.verified = &compositionVerifiedEvidence{
		digest: sha256.Sum256([]byte("qualified console evidence")),
		correlate: func(counters receipt.Counters) error {
			if counters != f.guest.Counters {
				t.Fatalf("unexpected guest correlation counters: %+v", counters)
			}

			return f.record("correlate", shutdown.HostFinalVerification)
		},
	}

	f.guest.ConsoleSHA256 = hex.EncodeToString(f.verified.digest[:])

	f.termination = requireHostTermination(
		t,
		hostTerminationOperations{
			done:      f.done,
			interrupt: f.interrupt,
			wait:      f.waitExit,
			kill:      unexpectedHostTerminationOperation(t),
		},
	)

	return f
}

func (f *shutdownCompositionFixture) record(
	stage string,
	expected shutdown.HostState,
) error {
	f.t.Helper()

	if f.coordinator == nil ||
		f.coordinator.state.State() != expected {
		f.t.Fatalf("unexpected shutdown state during %s", stage)
	}

	f.calls = append(f.calls, stage)

	if f.onStage != nil {
		f.onStage(stage)
	}

	if f.failAt == stage {
		return f.failure
	}

	return nil
}

func (f *shutdownCompositionFixture) closeProcess() {
	select {
	case <-f.done:
	default:
		close(f.done)
	}
}

func (f *shutdownCompositionFixture) interrupt() error {
	if f.termination.cleanupStarted {
		return f.record(
			"cleanup-interrupt",
			shutdown.HostFailed,
		)
	}

	return f.record("interrupt", shutdown.HostRequestShutdown)
}

func (f *shutdownCompositionFixture) waitExit(
	ctx context.Context,
) (process.ExitResult, error) {
	if f.termination.cleanupStarted {
		requireHostTerminationDeadline(
			f.t,
			ctx,
			hostCleanupGraceTimeout,
		)

		if err := f.record(
			"cleanup-wait",
			shutdown.HostFailed,
		); err != nil {
			return process.ExitResult{}, err
		}

		f.closeProcess()

		return process.ExitResult{}, f.cleanupErr
	}

	requireHostTerminationDeadline(
		f.t,
		ctx,
		hostControlledExitTimeout,
	)

	if err := f.record("exit", shutdown.HostAwaitExit); err != nil {
		return process.ExitResult{}, err
	}

	f.closeProcess()

	return process.ExitResult{
		Code:       0,
		Successful: true,
	}, nil
}

func (f *shutdownCompositionFixture) input(
	ctx context.Context,
	done <-chan struct{},
) (byte, error) {
	if f.reader == nil || f.reader.Len() == 0 {
		requireHostTerminationDeadline(
			f.t,
			ctx,
			hostShutdownReceiptTimeout,
		)

		var value receipt.Receipt

		switch f.readCount {
		case 0:
			if done != f.done {
				f.t.Fatal("guest readiness lost process ownership")
			}

			if err := f.record(
				"guest-ready",
				shutdown.HostAwaitGuestReady,
			); err != nil {
				return 0, err
			}

			value = f.ready

		case 1:
			if done != nil {
				f.t.Fatal("guest completion observes terminated process")
			}

			if err := f.record(
				"guest-completion",
				shutdown.HostAwaitGuestCompletion,
			); err != nil {
				return 0, err
			}

			value = f.guest

		default:
			f.t.Fatal("unexpected additional receipt acquisition")
		}

		encoded, err := receipt.Encode(value)
		if err != nil {
			f.t.Fatalf("invalid fixture receipt: %v", err)
		}

		f.reader = strings.NewReader(encoded + "\n")
		f.readCount++
	}

	return f.reader.ReadByte()
}

func (f *shutdownCompositionFixture) output(
	ctx context.Context,
	done <-chan struct{},
	line string,
) error {
	requireHostTerminationDeadline(
		f.t,
		ctx,
		hostShutdownPublishTimeout,
	)

	value, err := receipt.Parse(strings.TrimSuffix(line, "\n"))
	if err != nil {
		f.t.Fatalf("invalid published receipt: %v", err)
	}

	if value.RunID != compositionRunID {
		f.t.Fatalf("incorrect published run ID: %q", value.RunID)
	}

	switch value.Kind {
	case receipt.ShutdownAuthorized:
		if done != f.done {
			f.t.Fatal("authorization lost process ownership")
		}

		return f.record(
			"authorization",
			shutdown.HostAuthorizeGuest,
		)

	case receipt.HostStopped:
		if done != nil {
			f.t.Fatal("host completion observes terminated process")
		}

		if value.ConsoleSHA256 != f.guest.ConsoleSHA256 &&
			value.ConsoleSHA256 != hex.EncodeToString(f.verified.digest[:]) {
			f.t.Fatal("host completion lost qualified console digest")
		}

		return f.record(
			"host-stopped",
			shutdown.HostPublishCompletion,
		)

	default:
		f.t.Fatalf("unexpected published receipt: %s", value.Kind)

		return nil
	}
}

func (f *shutdownCompositionFixture) operations() hostShutdownOperations {
	return hostShutdownOperations{
		waitForBaseline: func(context.Context) (hostShutdownBaseline, error) {
			err := f.record(
				"baseline",
				shutdown.HostAwaitInactiveBaseline,
			)

			return f.baseline, err
		},

		waitForActive: func(
			_ context.Context,
			baseline hostShutdownBaseline,
			accepted time.Time,
		) (hostShutdownActive, error) {
			if !baseline.matches(f.baseline) ||
				!accepted.Equal(f.accepted) {
				f.t.Fatal("active observation lost shutdown baseline")
			}

			err := f.record(
				"active",
				shutdown.HostAwaitActiveEvidence,
			)

			return f.active, err
		},

		input:       f.input,
		output:      f.output,
		termination: f.termination,

		verifyFinal: func(
			expected hostevidence.ShutdownExpectation,
		) (hostShutdownVerified, error) {
			want := hostevidence.ShutdownExpectation{
				InstanceID:          f.baseline.instanceID,
				VMID:                f.baseline.vmID,
				RuntimeID:           f.baseline.runtimeID,
				BaselineTime:        f.baseline.timestamp,
				ReadinessAcceptedAt: f.accepted,
				ActiveTime:          f.active.timestamp,
				TCPRequests:         f.baseline.tcpRequests,
				UDPRequests:         f.baseline.udpRequests,
			}

			if expected != want {
				f.t.Fatalf(
					"shutdown expectation = %+v, want %+v",
					expected,
					want,
				)
			}

			if err := f.record(
				"verify",
				shutdown.HostVerifyFinalEvidence,
			); err != nil {
				return nil, err
			}

			return f.verified, nil
		},

		publishExit: func(
			exit process.ExitResult,
			digest [sha256.Size]byte,
		) error {
			if !exit.Successful ||
				exit.Code != 0 ||
				digest != f.verified.digest {
				f.t.Fatal("exit publication lost qualified observations")
			}

			return f.record(
				"publish-exit",
				shutdown.HostPublishExitEvidence,
			)
		},

		now: func() time.Time {
			if err := f.record(
				"accepted-time",
				shutdown.HostAwaitActiveEvidence,
			); err != nil {
				f.t.Fatal(err)
			}

			return f.accepted
		},
	}
}

func (f *shutdownCompositionFixture) acquire() *hostShutdownCoordinator {
	f.t.Helper()

	coordinator, err := newHostShutdownCoordinator(
		compositionRunID,
		f.operations(),
	)

	if err != nil {
		f.t.Fatal(err)
	}

	if coordinator == nil {
		f.t.Fatal("missing shutdown coordinator")
	}

	f.coordinator = coordinator

	return coordinator
}

func TestHostShutdownCompositionTimeoutContract(t *testing.T) {
	if hostShutdownReceiptTimeout != 300*time.Second ||
		hostShutdownPublishTimeout != 30*time.Second {
		t.Fatal("unexpected shutdown receipt deadline")
	}
}

func TestHostShutdownCompositionValid(t *testing.T) {
	f := newShutdownCompositionFixture(t)
	coordinator := f.acquire()

	result, err := coordinator.run(t.Context())

	if err != nil || result != f.verified {
		t.Fatalf("shutdown composition = %v", err)
	}

	if coordinator.state.State() != shutdown.HostCompleted {
		t.Fatalf("final shutdown state = %v", coordinator.state.State())
	}

	if !reflect.DeepEqual(f.calls, compositionStages) {
		t.Fatalf("shutdown composition calls = %v", f.calls)
	}

	if _, err := coordinator.run(t.Context()); !errors.Is(
		err,
		shutdown.ErrInvalidTransition,
	) {
		t.Fatalf("completed shutdown run repeated: %v", err)
	}

	if !reflect.DeepEqual(f.calls, compositionStages) {
		t.Fatal("repeated run executed additional operations")
	}
}

func TestHostShutdownCompositionOperationFailures(t *testing.T) {
	cases := []struct {
		stage string
		want  error
	}{
		{"baseline", nil},
		{"authorization", operator.ErrReceiptOutput},
		{"guest-ready", operator.ErrReceiptInput},
		{"active", nil},
		{"interrupt", nil},
		{"exit", nil},
		{"verify", nil},
		{"publish-exit", nil},
		{"host-stopped", operator.ErrReceiptOutput},
		{"guest-completion", operator.ErrReceiptInput},
		{"correlate", nil},
	}

	for _, tc := range cases {
		t.Run(tc.stage, func(t *testing.T) {
			f := newShutdownCompositionFixture(t)
			f.failAt = tc.stage

			coordinator := f.acquire()

			result, err := coordinator.run(t.Context())

			expected := tc.want
			if expected == nil {
				expected = f.failure
			}

			if result != nil || !errors.Is(err, expected) {
				t.Fatalf("failed shutdown composition = %v", err)
			}

			if coordinator.state.State() != shutdown.HostFailed {
				t.Fatal("failed composition did not invalidate run")
			}

			var want []string

			for _, stage := range compositionStages {
				want = append(want, stage)

				if stage == tc.stage {
					break
				}
			}

			switch tc.stage {
			case "baseline", "authorization", "guest-ready", "active":
				want = append(want, "cleanup-interrupt")
			}

			want = append(want, "cleanup-wait")

			if !reflect.DeepEqual(f.calls, want) {
				t.Fatalf(
					"failed composition calls = %v, want %v",
					f.calls,
					want,
				)
			}

			if _, err := coordinator.run(t.Context()); !errors.Is(
				err,
				shutdown.ErrInvalidTransition,
			) {
				t.Fatalf("failed shutdown run repeated: %v", err)
			}

			if !reflect.DeepEqual(f.calls, want) {
				t.Fatal("failed run executed additional operations")
			}
		})
	}
}

func TestHostShutdownCompositionInvalidReceipts(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*shutdownCompositionFixture)
		stage  string
	}{
		{
			name: "readiness_wrong_run",
			mutate: func(f *shutdownCompositionFixture) {
				f.ready.RunID = strings.Repeat("a", 32)
			},
			stage: "guest-ready",
		},
		{
			name: "completion_wrong_run",
			mutate: func(f *shutdownCompositionFixture) {
				f.guest.RunID = strings.Repeat("a", 32)
			},
			stage: "guest-completion",
		},
		{
			name: "completion_wrong_digest",
			mutate: func(f *shutdownCompositionFixture) {
				f.guest.ConsoleSHA256 = strings.Repeat("0", 64)
			},
			stage: "guest-completion",
		},
		{
			name: "completion_decreasing_counters",
			mutate: func(f *shutdownCompositionFixture) {
				f.guest.Counters.SentBytes = 1
			},
			stage: "guest-completion",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newShutdownCompositionFixture(t)
			tc.mutate(f)

			coordinator := f.acquire()

			result, err := coordinator.run(t.Context())

			if result != nil ||
				!errors.Is(err, shutdown.ErrInvalidReceipt) ||
				coordinator.state.State() != shutdown.HostFailed {
				t.Fatalf("invalid receipt composition = %v", err)
			}

			var want []string

			for _, stage := range compositionStages {
				want = append(want, stage)

				if stage == tc.stage {
					break
				}
			}

			if tc.stage == "guest-ready" {
				want = append(want, "cleanup-interrupt")
			}

			want = append(want, "cleanup-wait")

			if !reflect.DeepEqual(f.calls, want) {
				t.Fatalf("invalid receipt calls = %v, want %v", f.calls, want)
			}
		})
	}
}

func TestHostShutdownCompositionCleanupFailure(t *testing.T) {
	f := newShutdownCompositionFixture(t)

	f.failAt = "baseline"
	f.cleanupErr = errors.New("synthetic cleanup failure")

	coordinator := f.acquire()

	result, err := coordinator.run(t.Context())

	if result != nil ||
		!errors.Is(err, f.failure) ||
		!errors.Is(err, f.cleanupErr) {
		t.Fatalf("shutdown and cleanup failures = %v", err)
	}

	if coordinator.state.State() != shutdown.HostFailed {
		t.Fatal("cleanup failure did not preserve failed run")
	}

	want := []string{
		"baseline",
		"cleanup-interrupt",
		"cleanup-wait",
	}

	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("failed cleanup calls = %v", f.calls)
	}
}

func TestHostShutdownCompositionCancellation(t *testing.T) {
	for _, stage := range []string{"verify", "correlate"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			f := newShutdownCompositionFixture(t)

			f.onStage = func(current string) {
				if current == stage {
					cancel()
				}
			}

			coordinator := f.acquire()

			result, err := coordinator.run(ctx)

			if result != nil ||
				!errors.Is(err, context.Canceled) ||
				coordinator.state.State() != shutdown.HostFailed {
				t.Fatalf("cancelled shutdown composition = %v", err)
			}

			var want []string

			for _, current := range compositionStages {
				want = append(want, current)

				if current == stage {
					break
				}
			}

			want = append(want, "cleanup-wait")

			if !reflect.DeepEqual(f.calls, want) {
				t.Fatalf("cancelled composition calls = %v", f.calls)
			}
		})
	}
}

func TestHostShutdownCompositionInvalidOperations(t *testing.T) {
	result, err := newHostShutdownCoordinator(
		compositionRunID,
		hostShutdownOperations{},
	)

	if result != nil ||
		!errors.Is(err, errHostShutdownCoordinationUnavailable) {
		t.Fatalf("invalid shutdown composition = %v", err)
	}
}

func TestHostShutdownCompositionInvalidRunIdentity(t *testing.T) {
	f := newShutdownCompositionFixture(t)

	result, err := newHostShutdownCoordinator(
		"invalid",
		f.operations(),
	)

	if result != nil ||
		!errors.Is(err, shutdown.ErrInvalidRunIdentity) {
		t.Fatalf("invalid shutdown run identity = %v", err)
	}
}

func TestHostShutdownCompositionZeroValue(t *testing.T) {
	var coordinator hostShutdownCoordinator

	result, err := coordinator.run(t.Context())

	if result != nil ||
		!errors.Is(err, errHostShutdownCoordinationUnavailable) {
		t.Fatalf("zero value shutdown composition = %v", err)
	}
}
