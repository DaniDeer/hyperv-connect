package guest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func TestGuestGatewayNativeReadinessEarlierParentDeadline(
	t *testing.T,
) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		time.Second,
	)
	defer cancel()

	expected, ok := ctx.Deadline()
	if !ok {
		t.Fatal("parent has no deadline")
	}

	observations := 0
	probes := 0

	service := &guestServiceLifecycle{
		owned: true,
		execute: func(
			execution context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			observations++

			if operation != guestServiceShow {
				t.Fatal("readiness attempted service mutation")
			}

			deadline, ok := execution.Deadline()
			if !ok || !deadline.Equal(expected) {
				t.Fatal("native observation replaced parent deadline")
			}

			return guestServiceLifecycleActiveState(), nil
		},
	}

	err := waitForNativeGuestGatewayWith(
		ctx,
		service,
		guestGatewayNativeReadinessTestNetwork(),
		func(
			execution context.Context,
			_ networkprobe.GatewayHTTPSettings,
		) error {
			probes++

			deadline, ok := execution.Deadline()
			if !ok || !deadline.Equal(expected) {
				t.Fatal("native HTTP binding replaced parent deadline")
			}

			return nil
		},
		guestGatewayNativeReadinessRejectWait(t),
	)

	if err != nil ||
		!service.owned ||
		observations != 1 ||
		probes != 1 {
		t.Fatalf(
			"native parent deadline: observations=%d probes=%d err=%v",
			observations, probes, err,
		)
	}
}

func TestGuestGatewayNativeReadinessCancelledDuringHTTP(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	failure := errors.New("injected native HTTP failure")
	observations := 0

	service := &guestServiceLifecycle{
		owned: true,
		execute: func(
			_ context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			observations++

			if operation != guestServiceShow {
				t.Fatal("readiness attempted service mutation")
			}

			return guestServiceLifecycleActiveState(), nil
		},
	}

	err := waitForNativeGuestGatewayWith(
		ctx,
		service,
		guestGatewayNativeReadinessTestNetwork(),
		func(
			context.Context,
			networkprobe.GatewayHTTPSettings,
		) error {
			cancel()

			return failure
		},
		guestGatewayNativeReadinessRejectWait(t),
	)

	if !service.owned ||
		service.closed ||
		observations != 1 ||
		!errors.Is(err, errGuestGatewayReadiness) ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, failure) {
		t.Fatalf("cancelled native HTTP readiness: %v", err)
	}
}

func TestGuestGatewayNativeReadinessClosedOwnedHandle(t *testing.T) {
	service := guestGatewayNativeReadinessRejectExecution(t)
	service.closed = true

	err := waitForNativeGuestGatewayWith(
		t.Context(),
		service,
		guestGatewayNativeReadinessTestNetwork(),
		guestGatewayNativeReadinessRejectHTTP(t),
		guestGatewayNativeReadinessRejectWait(t),
	)

	if !errors.Is(err, errGuestGatewayReadiness) ||
		!service.owned ||
		!service.closed {
		t.Fatalf("inconsistent lifecycle handle: %v", err)
	}
}

func TestGuestGatewayNativeReadinessWaitExpiredParent(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	err := waitGuestGatewayRetry(ctx, time.Second)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired native retry context: %v", err)
	}
}

func TestGuestGatewayNativeReadinessNativeInvalidNetwork(t *testing.T) {
	service := guestGatewayNativeReadinessRejectExecution(t)

	err := waitForNativeGuestGateway(
		t.Context(),
		service,
		profile.GuestNetworkProfile{},
	)

	if !service.owned ||
		!errors.Is(err, errGuestGatewayReadiness) {
		t.Fatalf("invalid native gateway network: %v", err)
	}
}
