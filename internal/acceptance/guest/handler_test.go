package guest

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

type guestHandlerTestFixture struct {
	t               *testing.T
	mode            profile.Mode
	settings        profile.GuestProfile
	streams         guestNativePreflightStreams
	prepared        guestNativePreflight
	recoveryHold    *guestRecoveryHold
	shutdownHold    *guestShutdownHold
	initial         receipt.Counters
	recovered       receipt.Counters
	completion      receipt.Receipt
	elapsed         time.Duration
	events          []string
	failureStage    string
	failure         error
	cancellation    context.CancelFunc
	cancelStage     string
	pendingShutdown bool
}

func newGuestHandlerTestFixture(
	t *testing.T,
	mode profile.Mode,
) *guestHandlerTestFixture {
	t.Helper()

	return &guestHandlerTestFixture{
		t:    t,
		mode: mode,
		settings: profile.GuestProfile{
			ReportDirectory: t.TempDir(),
		},
		streams: guestNativePreflightStreams{
			input:       os.Stdin,
			output:      os.Stdout,
			diagnostics: os.Stderr,
		},
		prepared: guestNativePreflight{
			prepared: guestPreflight{
				mode:            mode,
				service:         &guestServiceLifecycle{},
				reportDirectory: t.TempDir(),
			},
		},
		recoveryHold: &guestRecoveryHold{},
		shutdownHold: &guestShutdownHold{},
		initial: receipt.Counters{
			SentDatagrams:     4,
			ReceivedDatagrams: 4,
			SentBytes:         160,
			ReceivedBytes:     256,
		},
		recovered: receipt.Counters{
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         40,
			ReceivedBytes:     64,
		},
		completion: receipt.Receipt{
			Kind:          receipt.GuestAccepted,
			RunID:         strings.Repeat("a", 32),
			ConsoleSHA256: strings.Repeat("b", 64),
			Counters: receipt.Counters{
				SentDatagrams:     2,
				ReceivedDatagrams: 2,
				SentBytes:         80,
				ReceivedBytes:     128,
			},
		},
		elapsed: 3 * time.Second,
		failure: errors.New("injected guest stage failure"),
	}
}

func (f *guestHandlerTestFixture) stage(name string) error {
	f.events = append(f.events, name)

	if name == f.cancelStage && f.cancellation != nil {
		f.cancellation()
	}

	if name == f.failureStage {
		return f.failure
	}

	return nil
}

func (f *guestHandlerTestFixture) expectEvents(
	expected ...string,
) {
	f.t.Helper()

	if !reflect.DeepEqual(f.events, expected) {
		f.t.Fatalf(
			"unexpected sequence:\n got: %v\nwant: %v",
			f.events,
			expected,
		)
	}
}

func (f *guestHandlerTestFixture) checkCleanupContext(
	ctx context.Context,
) {
	f.t.Helper()

	if ctx == nil || ctx.Err() != nil {
		f.t.Fatal("cleanup received inactive context")
	}

	if _, ok := ctx.Deadline(); !ok {
		f.t.Fatal("cleanup context has no deadline")
	}
}

func (f *guestHandlerTestFixture) operations() guestHandlerOperations {
	return guestHandlerOperations{
		prepare: func(
			_ context.Context,
			mode profile.Mode,
			settings profile.GuestProfile,
			streams guestNativePreflightStreams,
		) (guestNativePreflight, error) {
			if mode != f.mode ||
				settings.ReportDirectory != f.settings.ReportDirectory ||
				streams != f.streams {
				f.t.Fatal("preflight binding changed")
			}

			return f.prepared, f.stage("prepare")
		},

		initial: func(
			_ context.Context,
			prepared guestPreflight,
		) (receipt.Counters, error) {
			if prepared.service != f.prepared.prepared.service {
				f.t.Fatal("initial phase received foreign service")
			}

			return f.initial, f.stage("initial")
		},

		openRecovery: func(
			_ context.Context,
			_ networkprobe.ExternalProbeSettings,
		) (*guestRecoveryHold, error) {
			return f.recoveryHold, f.stage("open-recovery")
		},

		observeCapacity: func(
			_ context.Context,
			hold *guestRecoveryHold,
		) error {
			if hold != f.recoveryHold {
				f.t.Fatal("capacity observation received foreign hold")
			}

			return f.stage("observe-capacity")
		},

		recoverTransport: func(
			_ context.Context,
			prepared guestPreflight,
			hold *guestRecoveryHold,
		) (guestTransportRecoveryResult, error) {
			if prepared.service != f.prepared.prepared.service {
				f.t.Fatal("recovery received foreign service")
			}

			if f.mode == profile.ModeStandard && hold != nil {
				f.t.Fatal("standard mode received unexpected hold")
			}

			if f.mode == profile.ModeCapacity &&
				hold != f.recoveryHold {
				f.t.Fatal("capacity recovery received foreign hold")
			}

			return guestTransportRecoveryResult{
				elapsed: f.elapsed,
			}, f.stage("recover")
		},

		recovered: func(
			_ context.Context,
			prepared guestPreflight,
		) (receipt.Counters, error) {
			if prepared.service != f.prepared.prepared.service {
				f.t.Fatal("recovered phase received foreign service")
			}

			return f.recovered, f.stage("recovered")
		},

		publish: func(
			_ context.Context,
			directory string,
			value guestEvidence,
		) error {
			if directory != f.prepared.prepared.reportDirectory ||
				value.mode != f.mode {
				f.t.Fatal("evidence destination or mode changed")
			}

			switch value.phase {
			case guestEvidenceInitial:
				if value.counters != f.initial {
					f.t.Fatal("initial counters changed")
				}

				return f.stage("publish-initial")

			case guestEvidenceRecovery:
				if value.elapsed != f.elapsed {
					f.t.Fatal("recovery duration changed")
				}

				return f.stage("publish-recovery")

			case guestEvidenceRecovered:
				if value.counters != f.recovered {
					f.t.Fatal("recovered counters changed")
				}

				return f.stage("publish-recovered")

			case guestEvidenceShutdown:
				if value.completion != f.completion {
					f.t.Fatal("shutdown completion changed")
				}

				return f.stage("publish-shutdown")

			default:
				f.t.Fatal("unexpected evidence phase")
				return nil
			}
		},

		shutdown: func(
			ctx context.Context,
			prepared guestNativePreflight,
			complete guestHandlerCompletion,
		) (guestShutdownResult, error) {
			if prepared.prepared.service != f.prepared.prepared.service {
				f.t.Fatal("shutdown received foreign service")
			}

			if err := f.stage("shutdown"); err != nil {
				result := guestShutdownResult{}

				if f.pendingShutdown {
					result.pendingHold = f.shutdownHold
				}

				return result, err
			}

			if complete == nil {
				f.t.Fatal("missing completion evidence callback")
			}

			if err := complete(ctx, f.completion); err != nil {
				return guestShutdownResult{}, err
			}

			if err := f.stage("write-completion"); err != nil {
				return guestShutdownResult{}, err
			}

			return guestShutdownResult{
				completion: f.completion,
			}, nil
		},

		closeRecovery: func(
			ctx context.Context,
			hold *guestRecoveryHold,
		) error {
			if hold != f.recoveryHold {
				f.t.Fatal("cleanup received foreign recovery hold")
			}

			f.checkCleanupContext(ctx)

			return f.stage("close-recovery")
		},

		closeShutdown: func(
			ctx context.Context,
			hold *guestShutdownHold,
		) error {
			if hold != f.shutdownHold {
				f.t.Fatal("cleanup received foreign shutdown hold")
			}

			f.checkCleanupContext(ctx)

			return f.stage("close-shutdown")
		},

		closeService: func(
			ctx context.Context,
			service *guestServiceLifecycle,
		) error {
			if service != f.prepared.prepared.service {
				f.t.Fatal("cleanup received foreign service")
			}

			f.checkCleanupContext(ctx)

			return f.stage("close-service")
		},
	}
}

func (f *guestHandlerTestFixture) run(ctx context.Context) error {
	return runGuestHandlerWith(
		ctx,
		f.mode,
		f.settings,
		f.streams,
		f.operations(),
	)
}

func TestGuestHandlerStandardSequence(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeStandard)

	if err := f.run(t.Context()); err != nil {
		t.Fatal(err)
	}

	f.expectEvents(
		"prepare",
		"initial",
		"publish-initial",
		"recover",
		"publish-recovery",
		"recovered",
		"publish-recovered",
		"shutdown",
		"close-service",
		"publish-shutdown",
		"write-completion",
	)
}

func TestGuestHandlerCapacitySequence(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeCapacity)

	if err := f.run(t.Context()); err != nil {
		t.Fatal(err)
	}

	f.expectEvents(
		"prepare",
		"initial",
		"publish-initial",
		"open-recovery",
		"observe-capacity",
		"recover",
		"close-recovery",
		"publish-recovery",
		"recovered",
		"publish-recovered",
		"shutdown",
		"close-service",
		"publish-shutdown",
		"write-completion",
	)
}

func TestGuestHandlerStageFailures(t *testing.T) {
	stages := []string{
		"prepare",
		"initial",
		"publish-initial",
		"open-recovery",
		"observe-capacity",
		"recover",
		"close-recovery",
		"publish-recovery",
		"recovered",
		"publish-recovered",
		"shutdown",
		"close-service",
		"publish-shutdown",
		"write-completion",
	}

	for _, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			f := newGuestHandlerTestFixture(t, profile.ModeCapacity)
			f.failureStage = stage

			err := f.run(t.Context())

			if !errors.Is(err, errGuestHandler) ||
				!errors.Is(err, f.failure) {
				t.Fatalf("stage failure not preserved: %v", err)
			}

			if !containsGuestHandlerTestEvent(f.events, stage) {
				t.Fatal("configured failure stage not executed")
			}

			if stage != "write-completion" &&
				containsGuestHandlerTestEvent(
					f.events,
					"write-completion",
				) {
				t.Fatal("completion emitted after phase failure")
			}

			if !containsGuestHandlerTestEvent(
				f.events,
				"close-service",
			) {
				t.Fatal("owned service cleanup omitted")
			}
		})
	}
}

func containsGuestHandlerTestEvent(
	events []string,
	expected string,
) bool {
	for _, event := range events {
		if event == expected {
			return true
		}
	}

	return false
}

func TestGuestHandlerRecoveryFailureCleanup(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeCapacity)
	f.failureStage = "recover"

	if err := f.run(t.Context()); !errors.Is(err, f.failure) {
		t.Fatalf("recovery failure lost: %v", err)
	}

	f.expectEvents(
		"prepare",
		"initial",
		"publish-initial",
		"open-recovery",
		"observe-capacity",
		"recover",
		"close-recovery",
		"close-service",
	)
}

func TestGuestHandlerPendingShutdownCleanup(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeStandard)
	f.failureStage = "shutdown"
	f.pendingShutdown = true

	if err := f.run(t.Context()); !errors.Is(err, f.failure) {
		t.Fatalf("shutdown failure lost: %v", err)
	}

	f.expectEvents(
		"prepare",
		"initial",
		"publish-initial",
		"recover",
		"publish-recovery",
		"recovered",
		"publish-recovered",
		"shutdown",
		"close-shutdown",
		"close-service",
	)
}

func TestGuestHandlerCancelledBeforeStart(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeStandard)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := f.run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}

	if len(f.events) != 0 {
		t.Fatalf("cancelled execution acquired resources: %v", f.events)
	}
}

func TestGuestHandlerCancelledDuringRecovery(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeCapacity)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.cancellation = cancel
	f.cancelStage = "recover"

	if err := f.run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}

	f.expectEvents(
		"prepare",
		"initial",
		"publish-initial",
		"open-recovery",
		"observe-capacity",
		"recover",
		"close-recovery",
		"close-service",
	)
}

func TestGuestHandlerCombinedCleanupFailure(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeCapacity)
	f.failureStage = "recover"

	ops := f.operations()
	cleanupFailure := errors.New("injected cleanup failure")

	original := ops.closeRecovery

	ops.closeRecovery = func(
		ctx context.Context,
		hold *guestRecoveryHold,
	) error {
		return errors.Join(
			original(ctx, hold),
			cleanupFailure,
		)
	}

	err := runGuestHandlerWith(
		t.Context(),
		f.mode,
		f.settings,
		f.streams,
		ops,
	)

	if !errors.Is(err, f.failure) ||
		!errors.Is(err, cleanupFailure) {
		t.Fatalf("combined failure not preserved: %v", err)
	}

	f.expectEvents(
		"prepare",
		"initial",
		"publish-initial",
		"open-recovery",
		"observe-capacity",
		"recover",
		"close-recovery",
		"close-service",
	)
}

func TestGuestHandlerInvalidDependencies(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeStandard)

	ops := f.operations()
	ops.publish = nil

	err := runGuestHandlerWith(
		t.Context(),
		f.mode,
		f.settings,
		f.streams,
		ops,
	)

	if !errors.Is(err, errInvalidGuestHandler) {
		t.Fatalf("invalid dependencies accepted: %v", err)
	}

	if len(f.events) != 0 {
		t.Fatal("invalid dependencies executed operations")
	}
}

func TestGuestHandlerMissingContext(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeStandard)

	var missing context.Context

	err := f.run(missing)

	if !errors.Is(err, errInvalidGuestHandler) {
		t.Fatalf("missing context accepted: %v", err)
	}

	if len(f.events) != 0 {
		t.Fatal("missing context acquired resources")
	}
}

func TestGuestHandlerInvalidMode(t *testing.T) {
	var invalid profile.Mode

	f := newGuestHandlerTestFixture(t, invalid)

	err := f.run(t.Context())

	if !errors.Is(err, errInvalidGuestHandler) {
		t.Fatalf("invalid mode accepted: %v", err)
	}

	if len(f.events) != 0 {
		t.Fatal("invalid mode acquired resources")
	}
}
