package guest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

type guestNativeTransportRecoveryTestFixture struct {
	prepared   guestPreflight
	operations []string

	failure error
	failAt  string

	cancel   context.CancelFunc
	cancelAt string

	clockCalls int
	hold       *guestRecoveryHold
}

func newGuestNativeTransportRecoveryTestFixture(
	t *testing.T,
	mode profile.Mode,
) *guestNativeTransportRecoveryTestFixture {
	t.Helper()

	fixture := &guestNativeTransportRecoveryTestFixture{
		failure: errors.New("native transport recovery fixture failure"),
	}

	network := guestNativeGatewayRecoveryTestNetwork()

	fixture.prepared = guestPreflight{
		mode:            mode,
		network:         network,
		reportDirectory: t.TempDir(),
	}

	fixture.prepared.local.Source = network.Address.Addr()
	fixture.prepared.local.Gateway = network.Gateway.Address
	fixture.prepared.local.GatewayName = network.Gateway.Name

	fixture.prepared.external =
		newGuestInitialPhaseTestFixture(t).external

	fixture.prepared.service = &guestServiceLifecycle{
		owned: true,
		execute: func(
			_ context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			switch operation {
			case guestServiceAuthorize:
				return guestServiceState{}, fixture.step("authorize")

			case guestServiceShow:
				return guestServiceState{
					loadState:   "loaded",
					activeState: "inactive",
					subState:    "dead",
					result:      "success",
				}, nil

			case guestServiceStop:
				return guestServiceState{}, fixture.step("stop")

			case guestServiceStart:
				if fixture.hold != nil {
					if !fixture.hold.releaseRequested {
						t.Fatal("restart preceded coordinated held-flow release")
					}

					select {
					case <-fixture.hold.Done():

					default:
						t.Fatal("restart preceded held-flow closure")
					}
				}

				return guestServiceState{}, fixture.step("start")

			default:
				t.Fatalf("unexpected service operation: %v", operation)

				return guestServiceState{}, nil
			}
		},
	}

	return fixture
}

func (fixture *guestNativeTransportRecoveryTestFixture) step(
	stage string,
) error {
	fixture.operations = append(fixture.operations, stage)

	if stage == fixture.cancelAt && fixture.cancel != nil {
		fixture.cancel()
	}

	if stage == fixture.failAt {
		return fixture.failure
	}

	return nil
}

func (fixture *guestNativeTransportRecoveryTestFixture) observe(
	t *testing.T,
	stage string,
	network profile.GuestNetworkProfile,
) error {
	t.Helper()

	if network != fixture.prepared.network {
		t.Fatal("native transport recovery changed network identity")
	}

	if stage == "interrupted" {
		if fixture.prepared.service.owned {
			t.Fatal("interruption observed before service ownership release")
		}

		if fixture.hold != nil && fixture.hold.releaseRequested {
			t.Fatal("held flow released before interruption observation")
		}
	} else if !fixture.prepared.service.owned {
		t.Fatal("positive gateway observation without service ownership")
	}

	return fixture.step(stage)
}

func (fixture *guestNativeTransportRecoveryTestFixture) bindings(
	t *testing.T,
) guestNativeTransportRecoveryOperations {
	t.Helper()

	return guestNativeTransportRecoveryOperations{
		verifyInitial: func(
			_ context.Context,
			network profile.GuestNetworkProfile,
		) error {
			return fixture.observe(t, "initial", network)
		},
		awaitInterrupted: func(
			_ context.Context,
			network profile.GuestNetworkProfile,
		) error {
			return fixture.observe(t, "interrupted", network)
		},
		awaitRecovered: func(
			_ context.Context,
			network profile.GuestNetworkProfile,
		) error {
			return fixture.observe(t, "recovered", network)
		},
		now: func() time.Time {
			fixture.operations = append(fixture.operations, "clock")

			value := time.Unix(100, 0).Add(
				time.Duration(fixture.clockCalls) * 3 * time.Second,
			)

			fixture.clockCalls++

			return value
		},
	}
}

func (fixture *guestNativeTransportRecoveryTestFixture) openHold(
	t *testing.T,
	ctx context.Context,
	resource *guestRecoveryHoldTestFixture,
) *guestRecoveryHold {
	t.Helper()

	hold := resource.open(t, ctx)

	fixture.hold = hold

	t.Cleanup(func() {
		_ = hold.Close(ctx)

		waitGuestRecoveryHoldTestSignal(t, hold.Done())
	})

	return hold
}

func verifyGuestNativeTransportRecoverySuccess(
	t *testing.T,
	fixture *guestNativeTransportRecoveryTestFixture,
	result guestTransportRecoveryResult,
	err error,
) {
	t.Helper()

	want := []string{
		"authorize",
		"initial",
		"stop",
		"interrupted",
		"clock",
		"start",
		"recovered",
		"clock",
	}

	if err != nil ||
		result.elapsed != 3*time.Second ||
		!reflect.DeepEqual(fixture.operations, want) ||
		fixture.clockCalls != 2 ||
		!fixture.prepared.service.owned ||
		fixture.prepared.service.closed {
		t.Fatalf(
			"native recovery: result=%+v operations=%v owned=%t err=%v",
			result,
			fixture.operations,
			fixture.prepared.service.owned,
			err,
		)
	}
}

func TestGuestNativeTransportRecoveryStandardSequence(t *testing.T) {
	fixture := newGuestNativeTransportRecoveryTestFixture(
		t,
		profile.ModeStandard,
	)

	result, err := runNativeGuestTransportRecoveryWith(
		t.Context(),
		fixture.prepared,
		nil,
		fixture.bindings(t),
	)

	verifyGuestNativeTransportRecoverySuccess(
		t,
		fixture,
		result,
		err,
	)
}

func TestGuestNativeTransportRecoveryCapacitySequence(t *testing.T) {
	fixture := newGuestNativeTransportRecoveryTestFixture(
		t,
		profile.ModeCapacity,
	)

	resource := newGuestRecoveryHoldTestFixture(t)

	hold := fixture.openHold(t, t.Context(), resource)

	result, err := runNativeGuestTransportRecoveryWith(
		t.Context(),
		fixture.prepared,
		hold,
		fixture.bindings(t),
	)

	verifyGuestNativeTransportRecoverySuccess(
		t,
		fixture,
		result,
		err,
	)

	if !hold.releaseRequested {
		t.Fatal("coordinated held-flow release missing")
	}

	waitGuestRecoveryHoldTestSignal(t, hold.Done())
	waitGuestRecoveryHoldTestSignal(t, resource.closed)

	resource.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestNativeTransportRecoveryStageFailures(t *testing.T) {
	tests := []struct {
		stage string
		want  []string
		owned bool
	}{
		{
			stage: "authorize",
			want:  []string{"authorize"},
			owned: true,
		},
		{
			stage: "initial",
			want:  []string{"authorize", "initial"},
			owned: true,
		},
		{
			stage: "stop",
			want:  []string{"authorize", "initial", "stop"},
			owned: true,
		},
		{
			stage: "interrupted",
			want: []string{
				"authorize", "initial", "stop", "interrupted",
			},
		},
		{
			stage: "start",
			want: []string{
				"authorize", "initial", "stop",
				"interrupted", "clock", "start",
			},
			owned: true,
		},
		{
			stage: "recovered",
			want: []string{
				"authorize", "initial", "stop",
				"interrupted", "clock", "start", "recovered",
			},
			owned: true,
		},
	}

	for _, test := range tests {
		t.Run(test.stage, func(t *testing.T) {
			fixture := newGuestNativeTransportRecoveryTestFixture(
				t,
				profile.ModeStandard,
			)

			fixture.failAt = test.stage

			result, err := runNativeGuestTransportRecoveryWith(
				t.Context(),
				fixture.prepared,
				nil,
				fixture.bindings(t),
			)

			if result != (guestTransportRecoveryResult{}) ||
				!errors.Is(err, errGuestTransportRecovery) ||
				!errors.Is(err, fixture.failure) ||
				!reflect.DeepEqual(fixture.operations, test.want) ||
				fixture.prepared.service.owned != test.owned ||
				fixture.prepared.service.closed {
				t.Fatalf(
					"stage failure: stage=%s operations=%v owned=%t err=%v",
					test.stage,
					fixture.operations,
					fixture.prepared.service.owned,
					err,
				)
			}
		})
	}
}

func TestGuestNativeTransportRecoveryCombinedCancellation(t *testing.T) {
	fixture := newGuestNativeTransportRecoveryTestFixture(
		t,
		profile.ModeStandard,
	)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	fixture.cancel = cancel
	fixture.cancelAt = "interrupted"
	fixture.failAt = "interrupted"

	result, err := runNativeGuestTransportRecoveryWith(
		ctx,
		fixture.prepared,
		nil,
		fixture.bindings(t),
	)

	want := []string{
		"authorize",
		"initial",
		"stop",
		"interrupted",
	}

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, fixture.failure) ||
		!errors.Is(err, context.Canceled) ||
		!reflect.DeepEqual(fixture.operations, want) ||
		fixture.prepared.service.owned ||
		fixture.prepared.service.closed {
		t.Fatalf(
			"combined cancellation: operations=%v err=%v",
			fixture.operations,
			err,
		)
	}
}

func TestGuestNativeTransportRecoveryCapacityReleaseFailure(t *testing.T) {
	fixture := newGuestNativeTransportRecoveryTestFixture(
		t,
		profile.ModeCapacity,
	)

	resource := newGuestRecoveryHoldTestFixture(t)
	resource.closeErr = fixture.failure

	hold := fixture.openHold(t, t.Context(), resource)

	result, err := runNativeGuestTransportRecoveryWith(
		t.Context(),
		fixture.prepared,
		hold,
		fixture.bindings(t),
	)

	want := []string{
		"authorize",
		"initial",
		"stop",
		"interrupted",
	}

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, fixture.failure) ||
		!reflect.DeepEqual(fixture.operations, want) ||
		fixture.prepared.service.owned ||
		fixture.prepared.service.closed ||
		!hold.releaseRequested {
		t.Fatalf(
			"release failure: operations=%v released=%t err=%v",
			fixture.operations,
			hold.releaseRequested,
			err,
		)
	}

	waitGuestRecoveryHoldTestSignal(t, hold.Done())

	resource.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestNativeTransportRecoveryCapacityInterruptionFailure(t *testing.T) {
	fixture := newGuestNativeTransportRecoveryTestFixture(
		t,
		profile.ModeCapacity,
	)

	fixture.failAt = "interrupted"

	resource := newGuestRecoveryHoldTestFixture(t)
	hold := fixture.openHold(t, t.Context(), resource)

	result, err := runNativeGuestTransportRecoveryWith(
		t.Context(),
		fixture.prepared,
		hold,
		fixture.bindings(t),
	)

	want := []string{
		"authorize",
		"initial",
		"stop",
		"interrupted",
	}

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, fixture.failure) ||
		!reflect.DeepEqual(fixture.operations, want) ||
		fixture.prepared.service.owned ||
		fixture.prepared.service.closed ||
		hold.releaseRequested {
		t.Fatalf(
			"interruption failure: operations=%v err=%v",
			fixture.operations,
			err,
		)
	}

	select {
	case <-hold.Done():
		t.Fatal("recovery closed caller-owned held flow")

	default:
	}

	resource.verifyCounts(t, 1, 1, 1, 0)
}

func TestGuestNativeTransportRecoveryCompletedHold(t *testing.T) {
	fixture := newGuestNativeTransportRecoveryTestFixture(
		t,
		profile.ModeCapacity,
	)

	resource := newGuestRecoveryHoldTestFixture(t)
	resource.immediate = true
	resource.holdErr = fixture.failure

	hold := fixture.openHold(t, t.Context(), resource)

	waitGuestRecoveryHoldTestSignal(t, hold.Done())

	result, err := runNativeGuestTransportRecoveryWith(
		t.Context(),
		fixture.prepared,
		hold,
		fixture.bindings(t),
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errInvalidGuestTransportRecovery) ||
		!errors.Is(err, fixture.failure) ||
		len(fixture.operations) != 0 ||
		!fixture.prepared.service.owned ||
		fixture.prepared.service.closed {
		t.Fatalf(
			"completed hold: operations=%v err=%v",
			fixture.operations,
			err,
		)
	}

	resource.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestNativeTransportRecoveryInvalidResources(t *testing.T) {
	tests := []struct {
		name   string
		change func(*guestNativeTransportRecoveryTestFixture)
	}{
		{
			name: "missing service",
			change: func(f *guestNativeTransportRecoveryTestFixture) {
				f.prepared.service = nil
			},
		},
		{
			name: "unowned service",
			change: func(f *guestNativeTransportRecoveryTestFixture) {
				f.prepared.service.owned = false
			},
		},
		{
			name: "closed service",
			change: func(f *guestNativeTransportRecoveryTestFixture) {
				f.prepared.service.closed = true
			},
		},
		{
			name: "invalid service",
			change: func(f *guestNativeTransportRecoveryTestFixture) {
				f.prepared.service.execute = nil
			},
		},
		{
			name: "missing capacity hold",
			change: func(f *guestNativeTransportRecoveryTestFixture) {
				f.prepared.mode = profile.ModeCapacity
			},
		},
		{
			name: "invalid capacity hold",
			change: func(f *guestNativeTransportRecoveryTestFixture) {
				f.prepared.mode = profile.ModeCapacity
				f.hold = &guestRecoveryHold{}
			},
		},
		{
			name: "unexpected standard hold",
			change: func(f *guestNativeTransportRecoveryTestFixture) {
				f.hold = &guestRecoveryHold{}
			},
		},
		{
			name: "missing network identity",
			change: func(f *guestNativeTransportRecoveryTestFixture) {
				f.prepared.network = profile.GuestNetworkProfile{}
			},
		},
		{
			name: "inconsistent gateway identity",
			change: func(f *guestNativeTransportRecoveryTestFixture) {
				f.prepared.local.Gateway = f.prepared.local.Source
			},
		},
		{
			name: "missing report directory",
			change: func(f *guestNativeTransportRecoveryTestFixture) {
				f.prepared.reportDirectory = ""
			},
		},
		{
			name: "invalid mode",
			change: func(f *guestNativeTransportRecoveryTestFixture) {
				var invalid profile.Mode

				f.prepared.mode = invalid
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newGuestNativeTransportRecoveryTestFixture(
				t,
				profile.ModeStandard,
			)

			test.change(fixture)

			result, err := runNativeGuestTransportRecoveryWith(
				t.Context(),
				fixture.prepared,
				fixture.hold,
				fixture.bindings(t),
			)

			if result != (guestTransportRecoveryResult{}) ||
				!errors.Is(err, errInvalidGuestTransportRecovery) ||
				len(fixture.operations) != 0 {
				t.Fatalf(
					"invalid resources: operations=%v err=%v",
					fixture.operations,
					err,
				)
			}
		})
	}
}

func TestGuestNativeTransportRecoveryInvalidDependencies(t *testing.T) {
	tests := []struct {
		name   string
		change func(*guestNativeTransportRecoveryOperations)
	}{
		{
			name: "missing initial observation",
			change: func(ops *guestNativeTransportRecoveryOperations) {
				ops.verifyInitial = nil
			},
		},
		{
			name: "missing interruption observation",
			change: func(ops *guestNativeTransportRecoveryOperations) {
				ops.awaitInterrupted = nil
			},
		},
		{
			name: "missing restoration observation",
			change: func(ops *guestNativeTransportRecoveryOperations) {
				ops.awaitRecovered = nil
			},
		},
		{
			name: "missing clock",
			change: func(ops *guestNativeTransportRecoveryOperations) {
				ops.now = nil
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newGuestNativeTransportRecoveryTestFixture(
				t,
				profile.ModeStandard,
			)

			operations := fixture.bindings(t)

			test.change(&operations)

			result, err := runNativeGuestTransportRecoveryWith(
				t.Context(),
				fixture.prepared,
				nil,
				operations,
			)

			if result != (guestTransportRecoveryResult{}) ||
				!errors.Is(err, errInvalidGuestTransportRecovery) ||
				len(fixture.operations) != 0 {
				t.Fatalf("invalid dependencies: %v", err)
			}
		})
	}
}

func TestGuestNativeTransportRecoveryCancelledBeforeStart(t *testing.T) {
	fixture := newGuestNativeTransportRecoveryTestFixture(
		t,
		profile.ModeStandard,
	)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	result, err := runNativeGuestTransportRecoveryWith(
		ctx,
		fixture.prepared,
		nil,
		fixture.bindings(t),
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, context.Canceled) ||
		len(fixture.operations) != 0 ||
		!fixture.prepared.service.owned {
		t.Fatalf("cancelled recovery: %v", err)
	}
}

func TestGuestNativeTransportRecoveryNativeCancelled(t *testing.T) {
	fixture := newGuestNativeTransportRecoveryTestFixture(
		t,
		profile.ModeStandard,
	)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	result, err := runNativeGuestTransportRecovery(
		ctx,
		fixture.prepared,
		nil,
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, context.Canceled) ||
		len(fixture.operations) != 0 ||
		!fixture.prepared.service.owned {
		t.Fatalf("cancelled native recovery: %v", err)
	}
}

func TestGuestNativeTransportRecoveryNativeAuthorizationFailure(t *testing.T) {
	fixture := newGuestNativeTransportRecoveryTestFixture(
		t,
		profile.ModeStandard,
	)

	fixture.failAt = "authorize"

	result, err := runNativeGuestTransportRecovery(
		t.Context(),
		fixture.prepared,
		nil,
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, fixture.failure) ||
		!reflect.DeepEqual(fixture.operations, []string{"authorize"}) ||
		!fixture.prepared.service.owned ||
		fixture.prepared.service.closed {
		t.Fatalf(
			"native authorization failure: operations=%v err=%v",
			fixture.operations,
			err,
		)
	}
}
