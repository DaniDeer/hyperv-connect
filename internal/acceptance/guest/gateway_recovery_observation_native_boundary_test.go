package guest

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
)

func TestGuestNativeGatewayRecoveryNetworkBoundaries(t *testing.T) {
	tests := []struct {
		name    string
		address netip.Prefix
		gateway netip.Addr
	}{
		{
			name:    "missing prefix",
			gateway: netip.MustParseAddr("192.0.2.1"),
		},
		{
			name:    "missing gateway",
			address: netip.MustParsePrefix("192.0.2.2/24"),
		},
		{
			name:    "gateway outside guest network",
			address: netip.MustParsePrefix("192.0.2.2/24"),
			gateway: netip.MustParseAddr("198.51.100.1"),
		},
		{
			name:    "identical endpoint identities",
			address: netip.MustParsePrefix("192.0.2.2/24"),
			gateway: netip.MustParseAddr("192.0.2.2"),
		},
		{
			name:    "IPv6 endpoint",
			address: netip.MustParsePrefix("2001:db8::2/64"),
			gateway: netip.MustParseAddr("2001:db8::1"),
		},
		{
			name:    "unspecified source",
			address: netip.MustParsePrefix("0.0.0.0/0"),
			gateway: netip.MustParseAddr("192.0.2.1"),
		},
		{
			name:    "multicast gateway",
			address: netip.MustParsePrefix("192.0.2.2/0"),
			gateway: netip.MustParseAddr("224.0.0.1"),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(
				t.Context(),
				5*time.Second,
			)
			defer cancel()

			network := guestNativeGatewayRecoveryTestNetwork()
			network.Address = test.address
			network.Gateway.Address = test.gateway

			observe := func(
				context.Context,
				networkprobe.GatewayHTTPSettings,
			) (networkprobe.GatewayHTTPObservation, error) {
				t.Fatal("invalid network started observation")

				return 0, nil
			}

			wait := func(context.Context, time.Duration) error {
				t.Fatal("invalid network started retry wait")

				return nil
			}

			results := []error{
				verifyNativeGuestGatewayRecoveryInitialWith(
					ctx,
					network,
					observe,
				),
				waitForNativeGuestGatewayRecoveryWith(
					ctx,
					network,
					networkprobe.GatewayHTTPUnavailable,
					observe,
					wait,
				),
			}

			for _, err := range results {
				if !errors.Is(err, errGuestNativeGatewayRecovery) ||
					!errors.Is(err, errInvalidGuestGatewayRecoveryObservation) {
					t.Fatalf("invalid network accepted: %v", err)
				}
			}
		})
	}
}

func TestGuestNativeGatewayRecoveryInitialMissingDeadline(t *testing.T) {
	ctx := context.WithoutCancel(t.Context())

	err := verifyNativeGuestGatewayRecoveryInitialWith(
		ctx,
		guestNativeGatewayRecoveryTestNetwork(),
		func(
			context.Context,
			networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			t.Fatal("unbounded initial verification started")

			return 0, nil
		},
	)

	if !errors.Is(err, errGuestNativeGatewayRecovery) ||
		!errors.Is(err, errInvalidGuestGatewayRecoveryObservation) {
		t.Fatalf("missing initial deadline: %v", err)
	}
}

func TestGuestNativeGatewayRecoveryInitialInvalidResult(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	for _, state := range []networkprobe.GatewayHTTPObservation{
		0,
		networkprobe.GatewayHTTPObservation(255),
	} {
		calls := 0

		err := verifyNativeGuestGatewayRecoveryInitialWith(
			ctx,
			guestNativeGatewayRecoveryTestNetwork(),
			func(
				context.Context,
				networkprobe.GatewayHTTPSettings,
			) (networkprobe.GatewayHTTPObservation, error) {
				calls++

				return state, nil
			},
		)

		if calls != 1 ||
			!errors.Is(err, errGuestNativeGatewayRecovery) ||
			!errors.Is(err, errGuestGatewayRecoveryObservation) {
			t.Fatalf(
				"invalid initial state=%v calls=%d err=%v",
				state,
				calls,
				err,
			)
		}
	}
}

func TestGuestNativeGatewayRecoveryInitialEarlierParentDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	calls := 0

	err := verifyNativeGuestGatewayRecoveryInitialWith(
		ctx,
		guestNativeGatewayRecoveryTestNetwork(),
		func(
			execution context.Context,
			_ networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			calls++

			deadline, ok := execution.Deadline()
			parentDeadline, _ := ctx.Deadline()

			if !ok || !deadline.Equal(parentDeadline) {
				t.Fatal("initial probe did not inherit earlier parent deadline")
			}

			<-execution.Done()

			return networkprobe.GatewayHTTPReachable, nil
		},
	)

	if calls != 1 ||
		!errors.Is(err, errGuestNativeGatewayRecovery) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("late initial observation: calls=%d err=%v", calls, err)
	}
}

func TestGuestNativeGatewayRecoveryInitialAttemptTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	calls := 0

	err := verifyNativeGuestGatewayRecoveryInitialWith(
		ctx,
		guestNativeGatewayRecoveryTestNetwork(),
		func(
			execution context.Context,
			_ networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			calls++

			<-execution.Done()

			return networkprobe.GatewayHTTPReachable, nil
		},
	)

	if calls != 1 ||
		ctx.Err() != nil ||
		!errors.Is(err, errGuestNativeGatewayRecovery) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf(
			"initial attempt timeout: calls=%d parent=%v err=%v",
			calls,
			ctx.Err(),
			err,
		)
	}

	t.Log("Late initial HTTP response rejected without retry")
}

func TestGuestNativeGatewayRecoveryWaitAttemptTimeoutUnavailable(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	calls := 0

	err := waitForNativeGuestGatewayRecoveryWith(
		ctx,
		guestNativeGatewayRecoveryTestNetwork(),
		networkprobe.GatewayHTTPUnavailable,
		func(
			execution context.Context,
			_ networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			calls++

			<-execution.Done()

			if !errors.Is(execution.Err(), context.DeadlineExceeded) {
				t.Fatal("unexpected observation attempt completion")
			}

			// An explicitly negative observation remains valid
			// while the enclosing recovery budget is active.
			return networkprobe.GatewayHTTPUnavailable, nil
		},
		func(context.Context, time.Duration) error {
			t.Fatal("completed negative observation must not retry")

			return nil
		},
	)

	if err != nil || calls != 1 || ctx.Err() != nil {
		t.Fatalf(
			"negative timeout observation: calls=%d parent=%v err=%v",
			calls,
			ctx.Err(),
			err,
		)
	}

	t.Log("Classified unavailability accepted within overall recovery budget")
}

func TestGuestNativeGatewayRecoveryWaitLateReachableRetry(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	probes := 0
	waits := 0

	err := waitForNativeGuestGatewayRecoveryWith(
		ctx,
		guestNativeGatewayRecoveryTestNetwork(),
		networkprobe.GatewayHTTPReachable,
		func(
			execution context.Context,
			_ networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			probes++

			switch probes {
			case 1:
				<-execution.Done()

			case 2:
				if execution.Err() != nil {
					t.Fatal("retry inherited expired attempt context")
				}

			default:
				t.Fatal("unexpected additional recovery attempt")
			}

			return networkprobe.GatewayHTTPReachable, nil
		},
		func(
			execution context.Context,
			delay time.Duration,
		) error {
			waits++

			if delay != guestGatewayRecoveryRetryDelay {
				t.Fatalf("unexpected recovery retry delay: %v", delay)
			}

			return execution.Err()
		},
	)

	if err != nil ||
		probes != 2 ||
		waits != 1 ||
		ctx.Err() != nil {
		t.Fatalf(
			"late positive retry: probes=%d waits=%d parent=%v err=%v",
			probes,
			waits,
			ctx.Err(),
			err,
		)
	}

	t.Log("Late positive observation discarded and independently retried")
}
