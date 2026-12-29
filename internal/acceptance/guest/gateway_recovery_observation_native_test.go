package guest

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func guestNativeGatewayRecoveryTestNetwork() profile.GuestNetworkProfile {
	return profile.GuestNetworkProfile{
		Interface: "hvconnect0",
		Address:   netip.MustParsePrefix("192.0.2.2/24"),
		Gateway: profile.GuestGatewayProfile{
			Address: netip.MustParseAddr("192.0.2.1"),
			Name:    "gateway.hyperv-connect.test",
		},
	}
}

func verifyGuestNativeGatewayRecoveryTestSettings(
	t *testing.T,
	settings networkprobe.GatewayHTTPSettings,
) {
	t.Helper()

	want := networkprobe.GatewayHTTPSettings{
		Source:  netip.MustParseAddr("192.0.2.2"),
		Gateway: netip.MustParseAddr("192.0.2.1"),
	}

	if settings != want {
		t.Fatalf("HTTP settings=%+v, want=%+v", settings, want)
	}
}

func TestGuestNativeGatewayRecoveryInitialReachable(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	calls := 0

	err := verifyNativeGuestGatewayRecoveryInitialWith(
		ctx,
		guestNativeGatewayRecoveryTestNetwork(),
		func(
			execution context.Context,
			settings networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			calls++

			verifyGuestNativeGatewayRecoveryTestSettings(t, settings)

			deadline, ok := execution.Deadline()
			parentDeadline, _ := ctx.Deadline()

			if !ok || deadline.After(parentDeadline) {
				t.Fatal("initial observation escaped caller deadline")
			}

			return networkprobe.GatewayHTTPReachable, nil
		},
	)

	if err != nil || calls != 1 {
		t.Fatalf("initial verification: calls=%d err=%v", calls, err)
	}
}

func TestGuestNativeGatewayRecoveryInitialUnavailable(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	calls := 0

	err := verifyNativeGuestGatewayRecoveryInitialWith(
		ctx,
		guestNativeGatewayRecoveryTestNetwork(),
		func(
			context.Context,
			networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			calls++

			return networkprobe.GatewayHTTPUnavailable, nil
		},
	)

	if !errors.Is(err, errGuestNativeGatewayRecovery) ||
		calls != 1 {
		t.Fatalf("initial unavailability: calls=%d err=%v", calls, err)
	}
}

func TestGuestNativeGatewayRecoveryInitialFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	cause := errors.New("HTTP observation management failure")

	tests := []networkprobe.GatewayHTTPObservation{
		0,
		networkprobe.GatewayHTTPReachable,
		networkprobe.GatewayHTTPUnavailable,
	}

	for _, observed := range tests {
		calls := 0

		err := verifyNativeGuestGatewayRecoveryInitialWith(
			ctx,
			guestNativeGatewayRecoveryTestNetwork(),
			func(
				context.Context,
				networkprobe.GatewayHTTPSettings,
			) (networkprobe.GatewayHTTPObservation, error) {
				calls++

				return observed, cause
			},
		)

		if calls != 1 ||
			!errors.Is(err, errGuestNativeGatewayRecovery) ||
			!errors.Is(err, cause) {
			t.Fatalf(
				"initial failure: state=%v calls=%d err=%v",
				observed,
				calls,
				err,
			)
		}
	}
}

func TestGuestNativeGatewayRecoveryInitialCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	calls := 0

	err := verifyNativeGuestGatewayRecoveryInitialWith(
		ctx,
		guestNativeGatewayRecoveryTestNetwork(),
		func(
			context.Context,
			networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			calls++
			cancel()

			return networkprobe.GatewayHTTPReachable, nil
		},
	)

	if calls != 1 ||
		!errors.Is(err, errGuestNativeGatewayRecovery) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled initial observation: calls=%d err=%v", calls, err)
	}
}

func TestGuestNativeGatewayRecoveryInitialDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), -time.Second)
	defer cancel()

	err := verifyNativeGuestGatewayRecoveryInitialWith(
		ctx,
		guestNativeGatewayRecoveryTestNetwork(),
		func(
			context.Context,
			networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			t.Fatal("expired initial observation started a probe")

			return 0, nil
		},
	)

	if !errors.Is(err, errGuestNativeGatewayRecovery) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired initial observation: %v", err)
	}
}

func qualifyGuestNativeGatewayRecoverySequence(
	t *testing.T,
	expected networkprobe.GatewayHTTPObservation,
	sequence []networkprobe.GatewayHTTPObservation,
) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	operations := make([]string, 0)
	probes := 0

	err := waitForNativeGuestGatewayRecoveryWith(
		ctx,
		guestNativeGatewayRecoveryTestNetwork(),
		expected,
		func(
			execution context.Context,
			settings networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			verifyGuestNativeGatewayRecoveryTestSettings(t, settings)

			deadline, ok := execution.Deadline()
			parentDeadline, _ := ctx.Deadline()

			if !ok || deadline.After(parentDeadline) ||
				time.Until(deadline) > 2*time.Second {
				t.Fatal("recovery probe escaped its observation budget")
			}

			if probes >= len(sequence) {
				t.Fatal("unexpected additional recovery observation")
			}

			operations = append(operations, "observe")

			result := sequence[probes]
			probes++

			return result, nil
		},
		func(
			execution context.Context,
			delay time.Duration,
		) error {
			operations = append(operations, "wait")

			if delay != time.Second {
				t.Fatalf("unexpected recovery retry interval: %v", delay)
			}

			deadline, ok := execution.Deadline()
			parentDeadline, _ := ctx.Deadline()

			if !ok || !deadline.Equal(parentDeadline) {
				t.Fatal("retry wait did not inherit recovery deadline")
			}

			return nil
		},
	)

	want := make([]string, 0, 2*len(sequence)-1)

	for index := range sequence {
		if index > 0 {
			want = append(want, "wait")
		}

		want = append(want, "observe")
	}

	if err != nil ||
		probes != len(sequence) ||
		!reflect.DeepEqual(operations, want) {
		t.Fatalf(
			"recovery binding: operations=%v want=%v err=%v",
			operations,
			want,
			err,
		)
	}
}

func TestGuestNativeGatewayRecoveryWaitInterruption(t *testing.T) {
	qualifyGuestNativeGatewayRecoverySequence(
		t,
		networkprobe.GatewayHTTPUnavailable,
		[]networkprobe.GatewayHTTPObservation{
			networkprobe.GatewayHTTPReachable,
			networkprobe.GatewayHTTPReachable,
			networkprobe.GatewayHTTPUnavailable,
		},
	)
}

func TestGuestNativeGatewayRecoveryWaitRestoration(t *testing.T) {
	qualifyGuestNativeGatewayRecoverySequence(
		t,
		networkprobe.GatewayHTTPReachable,
		[]networkprobe.GatewayHTTPObservation{
			networkprobe.GatewayHTTPUnavailable,
			networkprobe.GatewayHTTPUnavailable,
			networkprobe.GatewayHTTPReachable,
		},
	)
}

func TestGuestNativeGatewayRecoveryWaitFailures(t *testing.T) {
	cause := errors.New("recovery dependency failure")

	tests := []struct {
		name      string
		probeErr  error
		waitErr   error
		wantWaits int
	}{
		{
			name:     "probe failure",
			probeErr: cause,
		},
		{
			name:      "wait failure",
			waitErr:   cause,
			wantWaits: 1,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			probes := 0
			waits := 0

			err := waitForNativeGuestGatewayRecoveryWith(
				ctx,
				guestNativeGatewayRecoveryTestNetwork(),
				networkprobe.GatewayHTTPUnavailable,
				func(
					context.Context,
					networkprobe.GatewayHTTPSettings,
				) (networkprobe.GatewayHTTPObservation, error) {
					probes++

					if test.probeErr != nil {
						return 0, test.probeErr
					}

					return networkprobe.GatewayHTTPReachable, nil
				},
				func(context.Context, time.Duration) error {
					waits++

					return test.waitErr
				},
			)

			if probes != 1 ||
				waits != test.wantWaits ||
				!errors.Is(err, errGuestNativeGatewayRecovery) ||
				!errors.Is(err, cause) {
				t.Fatalf(
					"recovery failure: probes=%d waits=%d err=%v",
					probes,
					waits,
					err,
				)
			}
		})
	}
}

func TestGuestNativeGatewayRecoveryWaitInvalidResults(t *testing.T) {
	cause := errors.New("inconsistent observation failure")

	tests := []struct {
		state networkprobe.GatewayHTTPObservation
		cause error
	}{
		{0, nil},
		{networkprobe.GatewayHTTPObservation(255), nil},
		{networkprobe.GatewayHTTPUnavailable, cause},
		{networkprobe.GatewayHTTPReachable, cause},
	}

	for _, test := range tests {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

		probes := 0

		err := waitForNativeGuestGatewayRecoveryWith(
			ctx,
			guestNativeGatewayRecoveryTestNetwork(),
			networkprobe.GatewayHTTPUnavailable,
			func(
				context.Context,
				networkprobe.GatewayHTTPSettings,
			) (networkprobe.GatewayHTTPObservation, error) {
				probes++

				return test.state, test.cause
			},
			func(context.Context, time.Duration) error {
				t.Fatal("invalid observation must not be retried")

				return nil
			},
		)

		cancel()

		if probes != 1 ||
			!errors.Is(err, errGuestNativeGatewayRecovery) ||
			(test.cause != nil && !errors.Is(err, test.cause)) {
			t.Fatalf(
				"invalid observation: state=%v probes=%d err=%v",
				test.state,
				probes,
				err,
			)
		}
	}
}

func TestGuestNativeGatewayRecoveryWaitCancellation(t *testing.T) {
	cause := errors.New("observation failed during cancellation")

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	probes := 0

	err := waitForNativeGuestGatewayRecoveryWith(
		ctx,
		guestNativeGatewayRecoveryTestNetwork(),
		networkprobe.GatewayHTTPUnavailable,
		func(
			context.Context,
			networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			probes++
			cancel()

			return 0, cause
		},
		func(context.Context, time.Duration) error {
			t.Fatal("cancelled recovery must not retry")

			return nil
		},
	)

	if probes != 1 ||
		!errors.Is(err, errGuestNativeGatewayRecovery) ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, cause) {
		t.Fatalf("cancelled recovery: probes=%d err=%v", probes, err)
	}
}

func TestGuestNativeGatewayRecoveryWaitDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	probes := 0

	err := waitForNativeGuestGatewayRecoveryWith(
		ctx,
		guestNativeGatewayRecoveryTestNetwork(),
		networkprobe.GatewayHTTPReachable,
		func(
			execution context.Context,
			_ networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			probes++

			<-execution.Done()

			// A completed response after expiration cannot
			// establish successful recovery.
			return networkprobe.GatewayHTTPReachable, nil
		},
		func(context.Context, time.Duration) error {
			t.Fatal("expired recovery must not retry")

			return nil
		},
	)

	if probes != 1 ||
		!errors.Is(err, errGuestNativeGatewayRecovery) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("late observation: probes=%d err=%v", probes, err)
	}
}

func TestGuestNativeGatewayRecoveryWaitMissingDeadline(t *testing.T) {
	ctx := context.WithoutCancel(t.Context())

	err := waitForNativeGuestGatewayRecoveryWith(
		ctx,
		guestNativeGatewayRecoveryTestNetwork(),
		networkprobe.GatewayHTTPReachable,
		func(
			context.Context,
			networkprobe.GatewayHTTPSettings,
		) (networkprobe.GatewayHTTPObservation, error) {
			t.Fatal("unbounded recovery must not start a probe")

			return 0, nil
		},
		func(context.Context, time.Duration) error {
			t.Fatal("unbounded recovery must not wait")

			return nil
		},
	)

	if !errors.Is(err, errGuestNativeGatewayRecovery) {
		t.Fatalf("missing deadline: %v", err)
	}
}

func TestGuestNativeGatewayRecoveryInvalidDependencies(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	var missing context.Context

	network := guestNativeGatewayRecoveryTestNetwork()

	observe := func(
		context.Context,
		networkprobe.GatewayHTTPSettings,
	) (networkprobe.GatewayHTTPObservation, error) {
		t.Fatal("invalid recovery must not start a probe")

		return 0, nil
	}

	wait := func(context.Context, time.Duration) error {
		t.Fatal("invalid recovery must not wait")

		return nil
	}

	tests := []error{
		verifyNativeGuestGatewayRecoveryInitialWith(
			missing, network, observe,
		),
		verifyNativeGuestGatewayRecoveryInitialWith(
			ctx, network, nil,
		),
		verifyNativeGuestGatewayRecoveryInitialWith(
			ctx, profile.GuestNetworkProfile{}, observe,
		),
		waitForNativeGuestGatewayRecoveryWith(
			missing, network,
			networkprobe.GatewayHTTPReachable,
			observe, wait,
		),
		waitForNativeGuestGatewayRecoveryWith(
			ctx, network,
			networkprobe.GatewayHTTPReachable,
			nil, wait,
		),
		waitForNativeGuestGatewayRecoveryWith(
			ctx, network,
			networkprobe.GatewayHTTPReachable,
			observe, nil,
		),
		waitForNativeGuestGatewayRecoveryWith(
			ctx, network,
			networkprobe.GatewayHTTPObservation(255),
			observe, wait,
		),
		waitForNativeGuestGatewayRecoveryWith(
			ctx, profile.GuestNetworkProfile{},
			networkprobe.GatewayHTTPReachable,
			observe, wait,
		),
	}

	for index, err := range tests {
		if !errors.Is(err, errGuestNativeGatewayRecovery) {
			t.Fatalf("invalid contract %d: %v", index, err)
		}
	}
}

func TestGuestNativeGatewayRecoveryNativeCancelled(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	cancel()

	network := guestNativeGatewayRecoveryTestNetwork()

	tests := []error{
		verifyNativeGuestGatewayRecoveryInitial(ctx, network),
		waitForNativeGuestGatewayInterruption(ctx, network),
		waitForNativeGuestGatewayRestoration(ctx, network),
	}

	for index, err := range tests {
		if !errors.Is(err, errGuestNativeGatewayRecovery) ||
			!errors.Is(err, context.Canceled) {
			t.Fatalf("native cancellation %d: %v", index, err)
		}
	}
}
