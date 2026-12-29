package guest

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestGuestNativeInitialPhaseExpiredDeadline(t *testing.T) {
	fixture := newGuestNativeInitialPhaseTestFixture(
		t,
		profile.ModeStandard,
	)

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	counters, err := runNativeGuestInitialPhase(
		ctx,
		fixture.prepared,
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf(
			"expired native phase: counters=%+v err=%v",
			counters,
			err,
		)
	}

	fixture.verifyOwnership(t, false)
}

func TestGuestNativeInitialPhaseStartFailureBeforeClaim(t *testing.T) {
	fixture := newGuestNativeInitialPhaseTestFixture(
		t,
		profile.ModeStandard,
	)

	fixture.withoutClaim = true
	fixture.phase.failAt = "start"

	counters, err := runNativeGuestInitialPhaseWith(
		t.Context(),
		fixture.prepared,
		fixture.operations(t, t.Context()),
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		!errors.Is(err, fixture.phase.failure) {
		t.Fatalf(
			"pre-ownership failure lost: counters=%+v err=%v",
			counters,
			err,
		)
	}

	fixture.phase.verifyCalls(t, []string{"start"})
	fixture.verifyOwnership(t, false)
}

func TestGuestNativeInitialPhaseClosedAfterStart(t *testing.T) {
	fixture := newGuestNativeInitialPhaseTestFixture(
		t,
		profile.ModeStandard,
	)

	operations := fixture.operations(t, t.Context())
	start := operations.startService

	operations.startService = func(
		ctx context.Context,
		service *guestServiceLifecycle,
	) error {
		err := start(ctx, service)
		service.closed = true

		return err
	}

	counters, err := runNativeGuestInitialPhaseWith(
		t.Context(),
		fixture.prepared,
		operations,
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		!fixture.prepared.service.owned ||
		!fixture.prepared.service.closed {
		t.Fatalf(
			"closed acquired service accepted: counters=%+v err=%v",
			counters,
			err,
		)
	}

	fixture.phase.verifyCalls(t, []string{"start"})
}

func TestGuestNativeInitialPhaseInvalidatedServiceAfterStart(t *testing.T) {
	fixture := newGuestNativeInitialPhaseTestFixture(
		t,
		profile.ModeStandard,
	)

	operations := fixture.operations(t, t.Context())
	start := operations.startService

	operations.startService = func(
		ctx context.Context,
		service *guestServiceLifecycle,
	) error {
		err := start(ctx, service)
		service.execute = nil

		return err
	}

	counters, err := runNativeGuestInitialPhaseWith(
		t.Context(),
		fixture.prepared,
		operations,
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		!fixture.prepared.service.owned ||
		fixture.prepared.service.closed {
		t.Fatalf(
			"invalidated service accepted: counters=%+v err=%v",
			counters,
			err,
		)
	}

	fixture.phase.verifyCalls(t, []string{"start"})
}

func TestGuestNativeInitialPhaseInvalidNetworkBoundaries(t *testing.T) {
	tests := map[string]func(*guestPreflight){
		"missing-interface": func(prepared *guestPreflight) {
			prepared.network.Interface = ""
		},
		"invalid-prefix": func(prepared *guestPreflight) {
			prepared.network.Address = netip.Prefix{}
		},
		"gateway-outside-prefix": func(prepared *guestPreflight) {
			prepared.network.Address = netip.PrefixFrom(
				prepared.local.Source,
				32,
			)
		},
	}

	for name, invalidate := range tests {
		t.Run(name, func(t *testing.T) {
			fixture := newGuestNativeInitialPhaseTestFixture(
				t,
				profile.ModeStandard,
			)

			prepared := fixture.prepared
			invalidate(&prepared)

			counters, err := runNativeGuestInitialPhaseWith(
				t.Context(),
				prepared,
				fixture.operations(t, t.Context()),
			)

			if counters != (receipt.Counters{}) ||
				!errors.Is(err, errGuestInitialPhase) ||
				len(fixture.phase.calls) != 0 {
				t.Fatalf(
					"invalid network boundary accepted: calls=%v err=%v",
					fixture.phase.calls,
					err,
				)
			}

			fixture.verifyOwnership(t, false)
		})
	}
}

func TestGuestNativeInitialPhaseNativeStartFailure(t *testing.T) {
	fixture := newGuestNativeInitialPhaseTestFixture(
		t,
		profile.ModeStandard,
	)

	failure := errors.New("native service observation failed")

	var observed []guestServiceOperation

	fixture.prepared.service.execute = func(
		_ context.Context,
		operation guestServiceOperation,
	) (guestServiceState, error) {
		observed = append(observed, operation)

		return guestServiceState{}, failure
	}

	counters, err := runNativeGuestInitialPhase(
		t.Context(),
		fixture.prepared,
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		!errors.Is(err, failure) {
		t.Fatalf(
			"native start failure lost: counters=%+v err=%v",
			counters,
			err,
		)
	}

	expected := []guestServiceOperation{guestServiceShow}

	if !reflect.DeepEqual(observed, expected) {
		t.Fatalf(
			"native start operations: got=%v want=%v",
			observed,
			expected,
		)
	}

	fixture.verifyOwnership(t, false)
}

func TestGuestNativeInitialPhaseNativeReadinessFailure(t *testing.T) {
	fixture := newGuestNativeInitialPhaseTestFixture(
		t,
		profile.ModeStandard,
	)

	failure := errors.New("native readiness observation failed")

	var observed []guestServiceOperation

	fixture.prepared.service.execute = func(
		_ context.Context,
		operation guestServiceOperation,
	) (guestServiceState, error) {
		observed = append(observed, operation)

		switch operation {
		case guestServiceShow:
			if len(observed) == 1 {
				return guestServiceState{
					loadState:   "loaded",
					activeState: "inactive",
					subState:    "dead",
					result:      "success",
				}, nil
			}

			return guestServiceState{}, failure

		case guestServiceStart:
			return guestServiceState{}, nil

		default:
			t.Fatalf("unexpected native service operation: %v", operation)

			return guestServiceState{}, failure
		}
	}

	counters, err := runNativeGuestInitialPhase(
		t.Context(),
		fixture.prepared,
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) ||
		!errors.Is(err, failure) {
		t.Fatalf(
			"native readiness failure lost: counters=%+v err=%v",
			counters,
			err,
		)
	}

	expected := []guestServiceOperation{
		guestServiceShow,
		guestServiceStart,
		guestServiceShow,
	}

	if !reflect.DeepEqual(observed, expected) {
		t.Fatalf(
			"native readiness operations: got=%v want=%v",
			observed,
			expected,
		)
	}

	fixture.verifyOwnership(t, true)
}

func TestGuestNativeInitialPhaseNativeMissingContext(t *testing.T) {
	fixture := newGuestNativeInitialPhaseTestFixture(
		t,
		profile.ModeStandard,
	)

	var missing context.Context

	counters, err := runNativeGuestInitialPhase(
		missing,
		fixture.prepared,
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errGuestInitialPhase) {
		t.Fatalf(
			"native missing context accepted: counters=%+v err=%v",
			counters,
			err,
		)
	}

	fixture.verifyOwnership(t, false)
}
