package guest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

type guestTransportRecoveryFixture struct {
	operations []string
	contexts   map[string]context.Context
	deadlines  map[string]time.Time
	failAt     string
	failure    error
	cancelAt   string
	cancel     context.CancelFunc
	nowCalls   int
	times      []time.Time
}

func newGuestTransportRecoveryFixture() *guestTransportRecoveryFixture {
	started := time.Unix(1_800_000_000, 0)

	return &guestTransportRecoveryFixture{
		contexts:  make(map[string]context.Context),
		deadlines: make(map[string]time.Time),
		times: []time.Time{
			started,
			started.Add(7*time.Second + 250*time.Millisecond),
		},
	}
}

func (fixture *guestTransportRecoveryFixture) step(
	name string,
) func(context.Context) error {
	return func(ctx context.Context) error {
		fixture.operations = append(fixture.operations, name)
		fixture.contexts[name] = ctx

		if deadline, ok := ctx.Deadline(); ok {
			fixture.deadlines[name] = deadline
		}

		if name == fixture.cancelAt && fixture.cancel != nil {
			fixture.cancel()
		}

		if name == fixture.failAt {
			return fixture.failure
		}

		return nil
	}
}

func (fixture *guestTransportRecoveryFixture) clock() time.Time {
	fixture.operations = append(fixture.operations, "clock")

	index := fixture.nowCalls
	fixture.nowCalls++

	if index >= len(fixture.times) {
		return time.Time{}
	}

	return fixture.times[index]
}

func (fixture *guestTransportRecoveryFixture) dependencies() guestTransportRecoveryOperations {
	return guestTransportRecoveryOperations{
		authorize:        fixture.step("authorize"),
		verifyInitial:    fixture.step("initial"),
		stopService:      fixture.step("stop"),
		awaitInterrupted: fixture.step("interrupted"),
		releaseHold:      fixture.step("release"),
		startService:     fixture.step("start"),
		awaitRecovered:   fixture.step("recovered"),
		now:              fixture.clock,
	}
}

func guestTransportRecoveryExpectedSequence(
	mode profile.Mode,
) []string {
	sequence := []string{
		"authorize",
		"initial",
		"stop",
		"interrupted",
	}

	if mode == profile.ModeCapacity {
		sequence = append(sequence, "release")
	}

	return append(
		sequence,
		"clock",
		"start",
		"recovered",
		"clock",
	)
}

func verifyGuestTransportRecoverySequence(
	t *testing.T,
	actual []string,
	expected []string,
) {
	t.Helper()

	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("operation sequence: got %v, want %v", actual, expected)
	}
}

func TestGuestTransportRecoveryTimingContract(t *testing.T) {
	if guestTransportRecoveryInitialTimeout != 2*time.Second ||
		guestTransportRecoveryInterruptionTimeout != 120*time.Second ||
		guestTransportRecoveryRestorationTimeout != 120*time.Second {
		t.Fatal("unexpected managed transport recovery timing contract")
	}
}

func TestGuestTransportRecoveryStandardSequence(t *testing.T) {
	fixture := newGuestTransportRecoveryFixture()
	operations := fixture.dependencies()
	operations.releaseHold = nil

	result, err := runGuestTransportRecoveryWith(
		t.Context(),
		profile.ModeStandard,
		operations,
	)

	if err != nil {
		t.Fatalf("standard recovery: %v", err)
	}

	if result.elapsed != 7*time.Second+250*time.Millisecond {
		t.Fatalf("unexpected recovery duration: %v", result.elapsed)
	}

	verifyGuestTransportRecoverySequence(
		t,
		fixture.operations,
		guestTransportRecoveryExpectedSequence(profile.ModeStandard),
	)
}

func TestGuestTransportRecoveryCapacitySequence(t *testing.T) {
	fixture := newGuestTransportRecoveryFixture()

	result, err := runGuestTransportRecoveryWith(
		t.Context(),
		profile.ModeCapacity,
		fixture.dependencies(),
	)

	if err != nil {
		t.Fatalf("capacity recovery: %v", err)
	}

	if result.elapsed != 7*time.Second+250*time.Millisecond {
		t.Fatalf("unexpected recovery duration: %v", result.elapsed)
	}

	verifyGuestTransportRecoverySequence(
		t,
		fixture.operations,
		guestTransportRecoveryExpectedSequence(profile.ModeCapacity),
	)
}

func TestGuestTransportRecoveryStandardDoesNotRelease(t *testing.T) {
	fixture := newGuestTransportRecoveryFixture()

	operations := fixture.dependencies()

	operations.releaseHold = func(context.Context) error {
		t.Fatal("standard recovery attempted to release capacity resources")
		return nil
	}

	_, err := runGuestTransportRecoveryWith(
		t.Context(),
		profile.ModeStandard,
		operations,
	)

	if err != nil {
		t.Fatal(err)
	}

	verifyGuestTransportRecoverySequence(
		t,
		fixture.operations,
		guestTransportRecoveryExpectedSequence(profile.ModeStandard),
	)
}

func TestGuestTransportRecoveryStageFailures(t *testing.T) {
	failure := errors.New("injected recovery stage failure")

	sequence := guestTransportRecoveryExpectedSequence(
		profile.ModeCapacity,
	)

	for index, stage := range sequence {
		if stage == "clock" {
			continue
		}

		t.Run(stage, func(t *testing.T) {
			fixture := newGuestTransportRecoveryFixture()
			fixture.failAt = stage
			fixture.failure = failure

			result, err := runGuestTransportRecoveryWith(
				t.Context(),
				profile.ModeCapacity,
				fixture.dependencies(),
			)

			if result != (guestTransportRecoveryResult{}) ||
				!errors.Is(err, errGuestTransportRecovery) ||
				!errors.Is(err, failure) {
				t.Fatalf("stage %s: result=%+v err=%v",
					stage, result, err)
			}

			verifyGuestTransportRecoverySequence(
				t,
				fixture.operations,
				sequence[:index+1],
			)
		})
	}
}

func TestGuestTransportRecoveryStageCancellation(t *testing.T) {
	sequence := guestTransportRecoveryExpectedSequence(
		profile.ModeCapacity,
	)

	for index, stage := range sequence {
		if stage == "clock" {
			continue
		}

		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			fixture := newGuestTransportRecoveryFixture()
			fixture.cancelAt = stage
			fixture.cancel = cancel

			result, err := runGuestTransportRecoveryWith(
				ctx,
				profile.ModeCapacity,
				fixture.dependencies(),
			)

			if result != (guestTransportRecoveryResult{}) ||
				!errors.Is(err, errGuestTransportRecovery) ||
				!errors.Is(err, context.Canceled) {
				t.Fatalf("stage %s: result=%+v err=%v",
					stage, result, err)
			}

			verifyGuestTransportRecoverySequence(
				t,
				fixture.operations,
				sequence[:index+1],
			)
		})
	}
}

func TestGuestTransportRecoveryCombinedFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	failure := errors.New("held resource release failed")

	fixture := newGuestTransportRecoveryFixture()
	fixture.cancelAt = "release"
	fixture.cancel = cancel
	fixture.failAt = "release"
	fixture.failure = failure

	result, err := runGuestTransportRecoveryWith(
		ctx,
		profile.ModeCapacity,
		fixture.dependencies(),
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, failure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("combined release failure: result=%+v err=%v",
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
		},
	)
}

func TestGuestTransportRecoveryCancelledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	fixture := newGuestTransportRecoveryFixture()

	result, err := runGuestTransportRecoveryWith(
		ctx,
		profile.ModeCapacity,
		fixture.dependencies(),
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, context.Canceled) ||
		len(fixture.operations) != 0 {
		t.Fatalf("cancelled recovery: result=%+v err=%v operations=%v",
			result, err, fixture.operations)
	}
}

func TestGuestTransportRecoveryExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	fixture := newGuestTransportRecoveryFixture()

	result, err := runGuestTransportRecoveryWith(
		ctx,
		profile.ModeStandard,
		fixture.dependencies(),
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, context.DeadlineExceeded) ||
		len(fixture.operations) != 0 {
		t.Fatalf("expired recovery: result=%+v err=%v operations=%v",
			result, err, fixture.operations)
	}
}

func TestGuestTransportRecoveryIndependentBudgets(t *testing.T) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	defer cancel()

	fixture := newGuestTransportRecoveryFixture()
	operations := fixture.dependencies()

	var initialBudget time.Duration
	var interruptedBudget time.Duration
	var restorationBudget time.Duration

	operations.verifyInitial = func(execution context.Context) error {
		deadline, ok := execution.Deadline()
		if !ok {
			t.Fatal("initial observation has no deadline")
		}

		initialBudget = time.Until(deadline)

		return fixture.step("initial")(execution)
	}

	operations.awaitInterrupted = func(execution context.Context) error {
		deadline, ok := execution.Deadline()
		if !ok {
			t.Fatal("interruption observation has no deadline")
		}

		interruptedBudget = time.Until(deadline)

		return fixture.step("interrupted")(execution)
	}

	operations.startService = func(execution context.Context) error {
		deadline, ok := execution.Deadline()
		if !ok {
			t.Fatal("service restart has no recovery deadline")
		}

		restorationBudget = time.Until(deadline)

		return fixture.step("start")(execution)
	}

	_, err := runGuestTransportRecoveryWith(
		ctx,
		profile.ModeCapacity,
		operations,
	)

	if err != nil {
		t.Fatal(err)
	}

	budgets := []struct {
		actual   time.Duration
		expected time.Duration
	}{
		{initialBudget, 2 * time.Second},
		{interruptedBudget, 120 * time.Second},
		{restorationBudget, 120 * time.Second},
	}

	for _, budget := range budgets {
		if budget.actual <= budget.expected-time.Second ||
			budget.actual > budget.expected {
			t.Fatalf("incorrect budget: got %v, want approximately %v",
				budget.actual, budget.expected)
		}
	}

	if fixture.contexts["interrupted"] == fixture.contexts["start"] {
		t.Fatal("interruption and restoration share the same context")
	}

	if !fixture.deadlines["start"].Equal(fixture.deadlines["recovered"]) {
		t.Fatal("service restart and recovery do not share a deadline")
	}

	if fixture.contexts["start"] != fixture.contexts["recovered"] {
		t.Fatal("service restart and recovery do not share a context")
	}

	for _, stage := range []string{"authorize", "stop", "release"} {
		if fixture.contexts[stage] != ctx {
			t.Fatalf("stage %s does not retain parent context", stage)
		}
	}

	for _, stage := range []string{"initial", "interrupted", "start"} {
		if !errors.Is(fixture.contexts[stage].Err(), context.Canceled) {
			t.Fatalf("stage %s retained an active context", stage)
		}
	}

	if ctx.Err() != nil {
		t.Fatalf("orchestration cancelled caller context: %v", ctx.Err())
	}
}

func TestGuestTransportRecoveryEarlierParentDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	fixture := newGuestTransportRecoveryFixture()

	_, err := runGuestTransportRecoveryWith(
		ctx,
		profile.ModeCapacity,
		fixture.dependencies(),
	)

	if err != nil {
		t.Fatal(err)
	}

	parentDeadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("parent context has no deadline")
	}

	for _, stage := range []string{"interrupted", "start", "recovered"} {
		if !fixture.deadlines[stage].Equal(parentDeadline) {
			t.Fatalf("stage %s did not retain earlier parent deadline",
				stage)
		}
	}

	initialDeadline, ok := fixture.deadlines["initial"]
	if !ok || !initialDeadline.Before(parentDeadline) {
		t.Fatal("initial observation did not retain its shorter budget")
	}
}

func TestGuestTransportRecoveryZeroDuration(t *testing.T) {
	fixture := newGuestTransportRecoveryFixture()
	fixture.times[1] = fixture.times[0]

	result, err := runGuestTransportRecoveryWith(
		t.Context(),
		profile.ModeStandard,
		fixture.dependencies(),
	)

	if err != nil || result.elapsed != 0 ||
		fixture.nowCalls != 2 {
		t.Fatalf("zero duration recovery: result=%+v err=%v clock=%d",
			result, err, fixture.nowCalls)
	}
}

func TestGuestTransportRecoveryInvalidClock(t *testing.T) {
	fixture := newGuestTransportRecoveryFixture()
	fixture.times[1] = fixture.times[0].Add(-time.Second)

	result, err := runGuestTransportRecoveryWith(
		t.Context(),
		profile.ModeStandard,
		fixture.dependencies(),
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		fixture.nowCalls != 2 {
		t.Fatalf("invalid recovery clock: result=%+v err=%v clock=%d",
			result, err, fixture.nowCalls)
	}
}

func TestGuestTransportRecoveryInvalidSettings(t *testing.T) {
	fixture := newGuestTransportRecoveryFixture()

	var invalid profile.Mode

	result, err := runGuestTransportRecoveryWith(
		t.Context(),
		invalid,
		fixture.dependencies(),
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errInvalidGuestTransportRecovery) ||
		len(fixture.operations) != 0 {
		t.Fatalf("invalid mode: result=%+v err=%v", result, err)
	}
}

func TestGuestTransportRecoveryInvalidDependencies(t *testing.T) {
	tests := []struct {
		name   string
		remove func(*guestTransportRecoveryOperations)
	}{
		{
			"authorize",
			func(value *guestTransportRecoveryOperations) {
				value.authorize = nil
			},
		},
		{
			"initial",
			func(value *guestTransportRecoveryOperations) {
				value.verifyInitial = nil
			},
		},
		{
			"stop",
			func(value *guestTransportRecoveryOperations) {
				value.stopService = nil
			},
		},
		{
			"interrupted",
			func(value *guestTransportRecoveryOperations) {
				value.awaitInterrupted = nil
			},
		},
		{
			"release",
			func(value *guestTransportRecoveryOperations) {
				value.releaseHold = nil
			},
		},
		{
			"start",
			func(value *guestTransportRecoveryOperations) {
				value.startService = nil
			},
		},
		{
			"recovered",
			func(value *guestTransportRecoveryOperations) {
				value.awaitRecovered = nil
			},
		},
		{
			"clock",
			func(value *guestTransportRecoveryOperations) {
				value.now = nil
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newGuestTransportRecoveryFixture()
			operations := fixture.dependencies()
			test.remove(&operations)

			result, err := runGuestTransportRecoveryWith(
				t.Context(),
				profile.ModeCapacity,
				operations,
			)

			if result != (guestTransportRecoveryResult{}) ||
				!errors.Is(err, errInvalidGuestTransportRecovery) ||
				len(fixture.operations) != 0 {
				t.Fatalf("invalid dependency: result=%+v err=%v",
					result, err)
			}
		})
	}
}

func TestGuestTransportRecoveryMissingContext(t *testing.T) {
	fixture := newGuestTransportRecoveryFixture()

	var missing context.Context

	result, err := runGuestTransportRecoveryWith(
		missing,
		profile.ModeStandard,
		fixture.dependencies(),
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errInvalidGuestTransportRecovery) ||
		len(fixture.operations) != 0 {
		t.Fatalf("missing context: result=%+v err=%v", result, err)
	}
}
