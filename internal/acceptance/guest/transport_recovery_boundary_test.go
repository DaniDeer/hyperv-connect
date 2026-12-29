package guest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func TestGuestTransportRecoveryCancelledDuringInitialClock(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	fixture := newGuestTransportRecoveryFixture()
	operations := fixture.dependencies()

	operations.now = func() time.Time {
		observed := fixture.clock()
		cancel()
		return observed
	}

	result, err := runGuestTransportRecoveryWith(
		ctx,
		profile.ModeCapacity,
		operations,
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled initial clock: result=%+v err=%v",
			result, err)
	}

	verifyGuestTransportRecoverySequence(
		t,
		fixture.operations,
		[]string{
			"authorize",
			"initial",
			"stop",
			"interrupted",
			"release",
			"clock",
		},
	)
}

func TestGuestTransportRecoveryCancelledDuringFinalClock(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	fixture := newGuestTransportRecoveryFixture()
	operations := fixture.dependencies()

	operations.now = func() time.Time {
		observed := fixture.clock()

		if fixture.nowCalls == 2 {
			cancel()
		}

		return observed
	}

	result, err := runGuestTransportRecoveryWith(
		ctx,
		profile.ModeCapacity,
		operations,
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled final clock: result=%+v err=%v",
			result, err)
	}

	verifyGuestTransportRecoverySequence(
		t,
		fixture.operations,
		guestTransportRecoveryExpectedSequence(profile.ModeCapacity),
	)
}

func TestGuestTransportRecoveryInitialObservationTimeout(t *testing.T) {
	fixture := newGuestTransportRecoveryFixture()
	operations := fixture.dependencies()

	operations.verifyInitial = func(execution context.Context) error {
		fixture.operations = append(
			fixture.operations,
			"initial",
		)

		// A successful return after expiry must not be accepted.
		<-execution.Done()

		return nil
	}

	started := time.Now()

	result, err := runGuestTransportRecoveryWith(
		t.Context(),
		profile.ModeCapacity,
		operations,
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("initial observation timeout: result=%+v err=%v",
			result, err)
	}

	if elapsed := time.Since(started); elapsed < 2*time.Second {
		t.Fatalf("initial observation returned prematurely: %v",
			elapsed)
	}

	verifyGuestTransportRecoverySequence(
		t,
		fixture.operations,
		[]string{"authorize", "initial"},
	)
}

func TestGuestTransportRecoverySharedRestorationDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		100*time.Millisecond,
	)
	defer cancel()

	fixture := newGuestTransportRecoveryFixture()
	operations := fixture.dependencies()

	failure := errors.New("restart failed at restoration deadline")

	operations.startService = func(execution context.Context) error {
		fixture.operations = append(
			fixture.operations,
			"start",
		)

		<-execution.Done()

		return failure
	}

	result, err := runGuestTransportRecoveryWith(
		ctx,
		profile.ModeCapacity,
		operations,
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, context.DeadlineExceeded) ||
		!errors.Is(err, failure) {
		t.Fatalf("expired restoration: result=%+v err=%v",
			result, err)
	}

	verifyGuestTransportRecoverySequence(
		t,
		fixture.operations,
		[]string{
			"authorize",
			"initial",
			"stop",
			"interrupted",
			"release",
			"clock",
			"start",
		},
	)
}

func TestGuestTransportRecoveryLateRestorationSuccess(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		100*time.Millisecond,
	)
	defer cancel()

	fixture := newGuestTransportRecoveryFixture()
	operations := fixture.dependencies()

	operations.awaitRecovered = func(execution context.Context) error {
		fixture.operations = append(
			fixture.operations,
			"recovered",
		)

		<-execution.Done()

		return nil
	}

	result, err := runGuestTransportRecoveryWith(
		ctx,
		profile.ModeStandard,
		operations,
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("late restoration success: result=%+v err=%v",
			result, err)
	}

	verifyGuestTransportRecoverySequence(
		t,
		fixture.operations,
		[]string{
			"authorize",
			"initial",
			"stop",
			"interrupted",
			"clock",
			"start",
			"recovered",
		},
	)
}

type guestTransportRecoveryDelayedDeadlineContext struct {
	context.Context
	deadline time.Time
}

func (ctx guestTransportRecoveryDelayedDeadlineContext) Deadline() (
	time.Time,
	bool,
) {
	return ctx.deadline, true
}

func TestGuestTransportRecoveryDelayedDeadlineNotification(t *testing.T) {
	ctx := guestTransportRecoveryDelayedDeadlineContext{
		Context:  context.WithoutCancel(t.Context()),
		deadline: time.Now().Add(-time.Second),
	}

	fixture := newGuestTransportRecoveryFixture()

	result, err := runGuestTransportRecoveryWith(
		ctx,
		profile.ModeCapacity,
		fixture.dependencies(),
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, context.DeadlineExceeded) ||
		len(fixture.operations) != 0 {
		t.Fatalf("delayed deadline: result=%+v err=%v operations=%v",
			result, err, fixture.operations)
	}
}

func TestGuestTransportRecoveryFailureDiagnostics(t *testing.T) {
	fixture := newGuestTransportRecoveryFixture()

	failure := errors.New("release acknowledgement unavailable")

	fixture.failAt = "release"
	fixture.failure = failure

	result, err := runGuestTransportRecoveryWith(
		t.Context(),
		profile.ModeCapacity,
		fixture.dependencies(),
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, failure) {
		t.Fatalf("release failure: result=%+v err=%v",
			result, err)
	}

	if !strings.Contains(err.Error(), "held-flow release") {
		t.Fatalf("missing release stage diagnostic: %v", err)
	}

	verifyGuestTransportRecoverySequence(
		t,
		fixture.operations,
		[]string{
			"authorize",
			"initial",
			"stop",
			"interrupted",
			"release",
		},
	)
}

func TestGuestTransportRecoveryCombinedClockFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	fixture := newGuestTransportRecoveryFixture()
	fixture.times[1] = fixture.times[0].Add(-time.Second)

	operations := fixture.dependencies()

	operations.now = func() time.Time {
		observed := fixture.clock()

		if fixture.nowCalls == 2 {
			cancel()
		}

		return observed
	}

	result, err := runGuestTransportRecoveryWith(
		ctx,
		profile.ModeStandard,
		operations,
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("combined clock failure: result=%+v err=%v",
			result, err)
	}

	if !strings.Contains(err.Error(), "recovery clock moved backwards") {
		t.Fatalf("missing clock failure diagnostic: %v", err)
	}
}
