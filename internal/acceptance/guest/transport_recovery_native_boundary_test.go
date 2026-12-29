package guest

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func TestGuestNativeTransportRecoveryPreviouslyReleasedHold(t *testing.T) {
	fixture := newGuestNativeTransportRecoveryTestFixture(
		t,
		profile.ModeCapacity,
	)

	resource := newGuestRecoveryHoldTestFixture(t)
	hold := fixture.openHold(t, t.Context(), resource)

	if err := hold.Release(t.Context()); err != nil {
		t.Fatal(err)
	}

	result, err := runNativeGuestTransportRecoveryWith(
		t.Context(),
		fixture.prepared,
		hold,
		fixture.bindings(t),
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errInvalidGuestTransportRecovery) ||
		len(fixture.operations) != 0 ||
		!fixture.prepared.service.owned ||
		fixture.prepared.service.closed {
		t.Fatalf("previously released hold: %v", err)
	}

	resource.verifyCounts(t, 1, 1, 1, 1)
}

func TestGuestNativeTransportRecoveryCapacityHoldCompletedBeforeStop(t *testing.T) {
	fixture := newGuestNativeTransportRecoveryTestFixture(
		t,
		profile.ModeCapacity,
	)

	resource := newGuestRecoveryHoldTestFixture(t)
	resource.holdErr = fixture.failure

	hold := fixture.openHold(t, t.Context(), resource)

	operations := fixture.bindings(t)
	verifyInitial := operations.verifyInitial

	operations.verifyInitial = func(
		ctx context.Context,
		network profile.GuestNetworkProfile,
	) error {
		if err := verifyInitial(ctx, network); err != nil {
			return err
		}

		hold.cancel()

		waitGuestRecoveryHoldTestSignal(t, hold.Done())

		return nil
	}

	result, err := runNativeGuestTransportRecoveryWith(
		t.Context(),
		fixture.prepared,
		hold,
		operations,
	)

	want := []string{"authorize", "initial"}

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, fixture.failure) ||
		!reflect.DeepEqual(fixture.operations, want) ||
		!fixture.prepared.service.owned ||
		fixture.prepared.service.closed ||
		hold.releaseRequested {
		t.Fatalf(
			"premature completion: operations=%v owned=%t err=%v",
			fixture.operations,
			fixture.prepared.service.owned,
			err,
		)
	}

	resource.verifyCounts(t, 1, 1, 1, 1)

	t.Log("Service stop prevented after premature held-flow completion")
}

func TestGuestNativeTransportRecoveryCapacityHoldCompletedDuringInterruption(t *testing.T) {
	fixture := newGuestNativeTransportRecoveryTestFixture(
		t,
		profile.ModeCapacity,
	)

	resource := newGuestRecoveryHoldTestFixture(t)
	resource.holdErr = fixture.failure

	hold := fixture.openHold(t, t.Context(), resource)

	operations := fixture.bindings(t)
	awaitInterrupted := operations.awaitInterrupted

	operations.awaitInterrupted = func(
		ctx context.Context,
		network profile.GuestNetworkProfile,
	) error {
		if err := awaitInterrupted(ctx, network); err != nil {
			return err
		}

		hold.cancel()

		waitGuestRecoveryHoldTestSignal(t, hold.Done())

		return nil
	}

	result, err := runNativeGuestTransportRecoveryWith(
		t.Context(),
		fixture.prepared,
		hold,
		operations,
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
			"premature interruption completion: operations=%v owned=%t err=%v",
			fixture.operations,
			fixture.prepared.service.owned,
			err,
		)
	}

	resource.verifyCounts(t, 1, 1, 1, 1)

	t.Log("Service restart prevented after premature held-flow completion")
}

func TestGuestNativeTransportRecoveryEarlierParentDeadline(t *testing.T) {
	fixture := newGuestNativeTransportRecoveryTestFixture(
		t,
		profile.ModeStandard,
	)

	ctx, cancel := context.WithTimeout(t.Context(), -time.Second)
	defer cancel()

	result, err := runNativeGuestTransportRecoveryWith(
		ctx,
		fixture.prepared,
		nil,
		fixture.bindings(t),
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errGuestTransportRecovery) ||
		!errors.Is(err, context.DeadlineExceeded) ||
		len(fixture.operations) != 0 ||
		!fixture.prepared.service.owned ||
		fixture.prepared.service.closed {
		t.Fatalf("expired parent recovery deadline: %v", err)
	}
}

func verifyGuestNativeTransportRecoveryDeadline(
	t *testing.T,
	ctx context.Context,
	parent context.Context,
	budget time.Duration,
) time.Time {
	t.Helper()

	deadline, ok := ctx.Deadline()
	parentDeadline, parentBounded := parent.Deadline()

	if !ok ||
		!parentBounded ||
		deadline.After(parentDeadline) ||
		time.Until(deadline) > budget ||
		ctx.Err() != nil {
		t.Fatalf(
			"invalid recovery deadline: deadline=%v parent=%v budget=%v",
			deadline,
			parentDeadline,
			budget,
		)
	}

	return deadline
}

func TestGuestNativeTransportRecoveryBudgetBinding(t *testing.T) {
	fixture := newGuestNativeTransportRecoveryTestFixture(
		t,
		profile.ModeStandard,
	)

	ctx, cancel := context.WithTimeout(
		t.Context(),
		5*time.Minute,
	)
	defer cancel()

	operations := fixture.bindings(t)

	initial := operations.verifyInitial
	interrupted := operations.awaitInterrupted
	recovered := operations.awaitRecovered

	operations.verifyInitial = func(
		execution context.Context,
		network profile.GuestNetworkProfile,
	) error {
		verifyGuestNativeTransportRecoveryDeadline(
			t,
			execution,
			ctx,
			guestTransportRecoveryInitialTimeout,
		)

		return initial(execution, network)
	}

	operations.awaitInterrupted = func(
		execution context.Context,
		network profile.GuestNetworkProfile,
	) error {
		verifyGuestNativeTransportRecoveryDeadline(
			t,
			execution,
			ctx,
			guestTransportRecoveryInterruptionTimeout,
		)

		return interrupted(execution, network)
	}

	var restartDeadline time.Time

	execute := fixture.prepared.service.execute

	fixture.prepared.service.execute = func(
		execution context.Context,
		operation guestServiceOperation,
	) (guestServiceState, error) {
		if operation == guestServiceStart {
			restartDeadline = verifyGuestNativeTransportRecoveryDeadline(
				t,
				execution,
				ctx,
				guestTransportRecoveryRestorationTimeout,
			)
		}

		return execute(execution, operation)
	}

	operations.awaitRecovered = func(
		execution context.Context,
		network profile.GuestNetworkProfile,
	) error {
		deadline := verifyGuestNativeTransportRecoveryDeadline(
			t,
			execution,
			ctx,
			guestTransportRecoveryRestorationTimeout,
		)

		if restartDeadline.IsZero() ||
			!deadline.Equal(restartDeadline) {
			t.Fatal("restoration deadline reset after service restart")
		}

		return recovered(execution, network)
	}

	result, err := runNativeGuestTransportRecoveryWith(
		ctx,
		fixture.prepared,
		nil,
		operations,
	)

	verifyGuestNativeTransportRecoverySuccess(
		t,
		fixture,
		result,
		err,
	)

	t.Log("Independent initial and interruption budgets and shared restoration deadline verified")
}

func TestGuestNativeTransportRecoveryNativeMissingContext(t *testing.T) {
	fixture := newGuestNativeTransportRecoveryTestFixture(
		t,
		profile.ModeStandard,
	)

	var missing context.Context

	result, err := runNativeGuestTransportRecovery(
		missing,
		fixture.prepared,
		nil,
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errInvalidGuestTransportRecovery) ||
		len(fixture.operations) != 0 {
		t.Fatalf("missing native recovery context: %v", err)
	}
}

func TestGuestNativeTransportRecoveryNetworkIdentityBoundaries(t *testing.T) {
	tests := []struct {
		name   string
		change func(*guestPreflight)
	}{
		{
			name: "missing interface",
			change: func(prepared *guestPreflight) {
				prepared.network.Interface = ""
			},
		},
		{
			name: "inconsistent source",
			change: func(prepared *guestPreflight) {
				prepared.local.Source =
					netip.MustParseAddr("192.0.2.3")
			},
		},
		{
			name: "inconsistent gateway name",
			change: func(prepared *guestPreflight) {
				prepared.local.GatewayName =
					"unexpected.example.test"
			},
		},
		{
			name: "missing gateway name",
			change: func(prepared *guestPreflight) {
				prepared.network.Gateway.Name = ""
				prepared.local.GatewayName = ""
			},
		},
		{
			name: "gateway outside guest network",
			change: func(prepared *guestPreflight) {
				address := netip.MustParseAddr("198.51.100.1")

				prepared.network.Gateway.Address = address
				prepared.local.Gateway = address
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newGuestNativeTransportRecoveryTestFixture(
				t,
				profile.ModeStandard,
			)

			test.change(&fixture.prepared)

			result, err := runNativeGuestTransportRecoveryWith(
				t.Context(),
				fixture.prepared,
				nil,
				fixture.bindings(t),
			)

			if result != (guestTransportRecoveryResult{}) ||
				!errors.Is(err, errInvalidGuestTransportRecovery) ||
				len(fixture.operations) != 0 ||
				!fixture.prepared.service.owned {
				t.Fatalf("invalid recovery network identity: %v", err)
			}
		})
	}
}

func TestGuestNativeTransportRecoveryStandardUnexpectedLiveHold(t *testing.T) {
	fixture := newGuestNativeTransportRecoveryTestFixture(
		t,
		profile.ModeStandard,
	)

	resource := newGuestRecoveryHoldTestFixture(t)
	hold := fixture.openHold(t, t.Context(), resource)

	result, err := runNativeGuestTransportRecoveryWith(
		t.Context(),
		fixture.prepared,
		hold,
		fixture.bindings(t),
	)

	if result != (guestTransportRecoveryResult{}) ||
		!errors.Is(err, errInvalidGuestTransportRecovery) ||
		len(fixture.operations) != 0 ||
		!fixture.prepared.service.owned ||
		hold.releaseRequested {
		t.Fatalf("unexpected standard-mode held resource: %v", err)
	}

	select {
	case <-hold.Done():
		t.Fatal("unexpected caller-owned resource was closed")

	default:
	}

	resource.verifyCounts(t, 1, 1, 1, 0)
}
