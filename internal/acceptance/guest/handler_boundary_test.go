package guest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestGuestHandlerBoundaryExpiredDeadline(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeStandard)

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	err := f.run(ctx)

	if !errors.Is(err, errGuestHandler) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired deadline not preserved: %v", err)
	}

	if len(f.events) != 0 {
		t.Fatalf("expired execution acquired resources: %v", f.events)
	}
}

func TestGuestHandlerBoundaryAliasedStreams(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeStandard)
	f.streams.output = f.streams.input

	if err := f.run(t.Context()); !errors.Is(
		err,
		errInvalidGuestHandler,
	) {
		t.Fatalf("aliased streams accepted: %v", err)
	}

	if len(f.events) != 0 {
		t.Fatal("invalid streams acquired resources")
	}
}

func TestGuestHandlerBoundaryMissingService(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeStandard)
	f.prepared.prepared.service = nil

	if err := f.run(t.Context()); !errors.Is(err, errGuestHandler) {
		t.Fatalf("missing service accepted: %v", err)
	}

	f.expectEvents("prepare")
}

func TestGuestHandlerBoundaryIncompletePreflight(t *testing.T) {
	for _, boundary := range []string{
		"report-directory",
		"mode",
	} {
		t.Run(boundary, func(t *testing.T) {
			f := newGuestHandlerTestFixture(
				t,
				profile.ModeStandard,
			)

			switch boundary {
			case "report-directory":
				f.prepared.prepared.reportDirectory = ""

			case "mode":
				f.prepared.prepared.mode = profile.ModeCapacity
			}

			if err := f.run(t.Context()); !errors.Is(
				err,
				errGuestHandler,
			) {
				t.Fatalf("inconsistent preflight accepted: %v", err)
			}

			f.expectEvents("prepare", "close-service")
		})
	}
}

func TestGuestHandlerBoundaryPartialRecoveryAcquisition(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeCapacity)
	f.failureStage = "open-recovery"

	if err := f.run(t.Context()); !errors.Is(err, f.failure) {
		t.Fatalf("partial acquisition failure lost: %v", err)
	}

	f.expectEvents(
		"prepare",
		"initial",
		"publish-initial",
		"open-recovery",
		"close-recovery",
		"close-service",
	)
}

func TestGuestHandlerBoundaryMissingRecoveryAcquisition(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeCapacity)
	ops := f.operations()

	ops.openRecovery = func(
		_ context.Context,
		_ networkprobe.ExternalProbeSettings,
	) (*guestRecoveryHold, error) {
		return nil, f.stage("open-recovery")
	}

	err := runGuestHandlerWith(
		t.Context(),
		f.mode,
		f.settings,
		f.streams,
		ops,
	)

	if !errors.Is(err, errGuestHandler) {
		t.Fatalf("missing hold accepted: %v", err)
	}

	f.expectEvents(
		"prepare",
		"initial",
		"publish-initial",
		"open-recovery",
		"close-service",
	)
}

func TestGuestHandlerBoundaryCancelledDuringPublication(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeCapacity)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.cancellation = cancel
	f.cancelStage = "publish-initial"

	if err := f.run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("publication cancellation lost: %v", err)
	}

	f.expectEvents(
		"prepare",
		"initial",
		"publish-initial",
		"close-service",
	)
}

func TestGuestHandlerBoundaryFinalEvidenceFailure(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeStandard)
	f.failureStage = "publish-shutdown"

	if err := f.run(t.Context()); !errors.Is(err, f.failure) {
		t.Fatalf("final evidence failure lost: %v", err)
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
	)

	t.Log("Successful completion receipt prevented after evidence failure")
}

func TestGuestHandlerBoundaryIncompleteShutdown(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeStandard)
	ops := f.operations()

	ops.shutdown = func(
		_ context.Context,
		_ guestNativePreflight,
		_ guestHandlerCompletion,
	) (guestShutdownResult, error) {
		return guestShutdownResult{
			completion: f.completion,
		}, f.stage("shutdown")
	}

	err := runGuestHandlerWith(
		t.Context(),
		f.mode,
		f.settings,
		f.streams,
		ops,
	)

	if !errors.Is(err, errGuestHandler) {
		t.Fatalf("shutdown without completion callback accepted: %v", err)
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
	)
}

func TestGuestHandlerBoundaryInvalidCompletion(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeStandard)
	ops := f.operations()

	ops.shutdown = func(
		ctx context.Context,
		_ guestNativePreflight,
		complete guestHandlerCompletion,
	) (guestShutdownResult, error) {
		_ = f.stage("shutdown")

		return guestShutdownResult{}, complete(
			ctx,
			receipt.Receipt{},
		)
	}

	err := runGuestHandlerWith(
		t.Context(),
		f.mode,
		f.settings,
		f.streams,
		ops,
	)

	if !errors.Is(err, receipt.ErrInvalidReceipt) {
		t.Fatalf("invalid completion accepted: %v", err)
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
	)
}

func TestGuestHandlerBoundaryRepeatedCompletion(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeStandard)
	ops := f.operations()

	ops.shutdown = func(
		ctx context.Context,
		_ guestNativePreflight,
		complete guestHandlerCompletion,
	) (guestShutdownResult, error) {
		_ = f.stage("shutdown")

		if err := complete(ctx, f.completion); err != nil {
			return guestShutdownResult{}, err
		}

		return guestShutdownResult{}, complete(
			ctx,
			f.completion,
		)
	}

	err := runGuestHandlerWith(
		t.Context(),
		f.mode,
		f.settings,
		f.streams,
		ops,
	)

	if !errors.Is(err, errGuestHandler) {
		t.Fatalf("repeated completion accepted: %v", err)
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
	)
}

func TestGuestHandlerBoundaryIndependentCleanupContext(t *testing.T) {
	f := newGuestHandlerTestFixture(t, profile.ModeCapacity)
	ops := f.operations()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.cancellation = cancel
	f.cancelStage = "observe-capacity"

	originalRecovery := ops.closeRecovery
	originalService := ops.closeService

	var recoveryContext context.Context

	ops.closeRecovery = func(
		cleanup context.Context,
		hold *guestRecoveryHold,
	) error {
		recoveryContext = cleanup

		return originalRecovery(cleanup, hold)
	}

	ops.closeService = func(
		cleanup context.Context,
		service *guestServiceLifecycle,
	) error {
		if recoveryContext == nil ||
			recoveryContext == cleanup ||
			recoveryContext.Err() == nil {
			t.Fatal("cleanup contexts were not independently released")
		}

		return originalService(cleanup, service)
	}

	err := runGuestHandlerWith(
		ctx,
		f.mode,
		f.settings,
		f.streams,
		ops,
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}

	f.expectEvents(
		"prepare",
		"initial",
		"publish-initial",
		"open-recovery",
		"observe-capacity",
		"close-recovery",
		"close-service",
	)

	t.Log("Independent bounded cleanup contexts verified")
}
