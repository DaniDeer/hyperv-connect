package guest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func guestServiceLifecycleCleanState() guestServiceState {
	return guestServiceState{
		loadState:   "loaded",
		activeState: "inactive",
		subState:    "dead",
		result:      "success",
	}
}

func guestServiceLifecycleActiveState() guestServiceState {
	return guestServiceState{
		loadState:   "loaded",
		activeState: "active",
		subState:    "running",
		result:      "success",
	}
}

func assertGuestServiceLifecycleOperations(
	t *testing.T,
	actual []guestServiceOperation,
	expected ...guestServiceOperation,
) {
	t.Helper()

	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf(
			"service operations: actual=%v expected=%v",
			actual, expected,
		)
	}
}

func TestGuestServiceLifecycleTimingContract(t *testing.T) {
	if guestServiceLifecycleCleanupTimeout != 50*time.Second {
		t.Fatalf(
			"unexpected cleanup timeout: %v",
			guestServiceLifecycleCleanupTimeout,
		)
	}
}

func TestGuestServiceLifecyclePrepareValid(t *testing.T) {
	var operations []guestServiceOperation

	service, err := prepareGuestServiceWith(
		t.Context(),
		func(
			_ context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			operations = append(operations, operation)

			if operation == guestServiceShow {
				return guestServiceLifecycleCleanState(), nil
			}

			return guestServiceState{}, nil
		},
	)

	if err != nil ||
		service == nil ||
		service.owned ||
		service.execute == nil {
		t.Fatalf("prepared service: service=%v err=%v", service, err)
	}

	assertGuestServiceLifecycleOperations(
		t,
		operations,
		guestServiceShow,
		guestServiceAuthorize,
	)
}

func TestGuestServiceLifecyclePrepareFailures(t *testing.T) {
	failure := errors.New("injected preparation failure")

	tests := []struct {
		name       string
		state      guestServiceState
		failAt     guestServiceOperation
		cause      error
		operations []guestServiceOperation
	}{
		{
			name:       "observation failure",
			failAt:     guestServiceShow,
			cause:      failure,
			operations: []guestServiceOperation{guestServiceShow},
		},
		{
			name:       "foreign running service",
			state:      guestServiceLifecycleActiveState(),
			cause:      errGuestServiceNotStopped,
			operations: []guestServiceOperation{guestServiceShow},
		},
		{
			name:   "authorization failure",
			state:  guestServiceLifecycleCleanState(),
			failAt: guestServiceAuthorize,
			cause:  failure,
			operations: []guestServiceOperation{
				guestServiceShow,
				guestServiceAuthorize,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var operations []guestServiceOperation

			service, err := prepareGuestServiceWith(
				t.Context(),
				func(
					_ context.Context,
					operation guestServiceOperation,
				) (guestServiceState, error) {
					operations = append(operations, operation)

					if errors.Is(test.cause, failure) && operation == test.failAt {
						return guestServiceState{}, failure
					}

					if operation == guestServiceShow {
						return test.state, nil
					}

					return guestServiceState{}, nil
				},
			)

			if service != nil ||
				!errors.Is(err, errGuestServiceLifecycle) ||
				!errors.Is(err, test.cause) {
				t.Fatalf("preparation failure: service=%v err=%v", service, err)
			}

			assertGuestServiceLifecycleOperations(
				t, operations, test.operations...,
			)
		})
	}
}

func TestGuestServiceLifecyclePrepareCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var operations []guestServiceOperation

	service, err := prepareGuestServiceWith(
		ctx,
		func(
			_ context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			operations = append(operations, operation)

			cancel()

			return guestServiceLifecycleCleanState(), nil
		},
	)

	if service != nil ||
		!errors.Is(err, errGuestServiceLifecycle) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled preparation: service=%v err=%v", service, err)
	}

	assertGuestServiceLifecycleOperations(
		t, operations, guestServiceShow,
	)
}

func TestGuestServiceLifecycleStartOwnership(t *testing.T) {
	failure := errors.New("injected start failure")

	tests := []struct {
		name   string
		err    error
		cancel bool
	}{
		{name: "successful start"},
		{name: "failed start", err: failure},
		{name: "cancelled start", cancel: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			var operations []guestServiceOperation

			service := &guestServiceLifecycle{}

			service.execute = func(
				_ context.Context,
				operation guestServiceOperation,
			) (guestServiceState, error) {
				operations = append(operations, operation)

				if operation == guestServiceShow {
					if service.owned {
						t.Fatal("ownership claimed before clean state validation")
					}

					return guestServiceLifecycleCleanState(), nil
				}

				if operation != guestServiceStart || !service.owned {
					t.Fatal("start attempted without service ownership")
				}

				if test.cancel {
					cancel()
				}

				return guestServiceState{}, test.err
			}

			err := service.Start(ctx)

			if !service.owned {
				t.Fatal("service ownership was not retained")
			}

			switch {
			case test.cancel:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("cancelled start: %v", err)
				}
			case test.err != nil:
				if !errors.Is(err, test.err) {
					t.Fatalf("failed start: %v", err)
				}
			default:
				if err != nil {
					t.Fatal(err)
				}
			}

			assertGuestServiceLifecycleOperations(
				t,
				operations,
				guestServiceShow,
				guestServiceStart,
			)
		})
	}
}

func TestGuestServiceLifecycleStartForeignService(t *testing.T) {
	var operations []guestServiceOperation

	service := &guestServiceLifecycle{
		execute: func(
			_ context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			operations = append(operations, operation)

			return guestServiceLifecycleActiveState(), nil
		},
	}

	err := service.Start(t.Context())

	if service.owned ||
		!errors.Is(err, errGuestServiceLifecycle) ||
		!errors.Is(err, errGuestServiceNotStopped) {
		t.Fatalf("foreign service: owned=%v err=%v", service.owned, err)
	}

	assertGuestServiceLifecycleOperations(
		t, operations, guestServiceShow,
	)
}

func TestGuestServiceLifecycleStartCancellationBeforeClaim(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var operations []guestServiceOperation

	service := &guestServiceLifecycle{
		execute: func(
			_ context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			operations = append(operations, operation)

			cancel()

			return guestServiceLifecycleCleanState(), nil
		},
	}

	err := service.Start(ctx)

	if service.owned || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled claim: owned=%v err=%v", service.owned, err)
	}

	assertGuestServiceLifecycleOperations(
		t, operations, guestServiceShow,
	)
}

func TestGuestServiceLifecycleStopRelease(t *testing.T) {
	var operations []guestServiceOperation

	service := &guestServiceLifecycle{owned: true}

	service.execute = func(
		_ context.Context,
		operation guestServiceOperation,
	) (guestServiceState, error) {
		operations = append(operations, operation)

		if !service.owned {
			t.Fatal("ownership released before clean stop observation")
		}

		if operation == guestServiceShow {
			return guestServiceLifecycleCleanState(), nil
		}

		return guestServiceState{}, nil
	}

	err := service.Stop(t.Context())

	if err != nil || service.owned {
		t.Fatalf("stop: owned=%v err=%v", service.owned, err)
	}

	assertGuestServiceLifecycleOperations(
		t,
		operations,
		guestServiceStop,
		guestServiceShow,
	)
}

func TestGuestServiceLifecycleStopFailures(t *testing.T) {
	failure := errors.New("injected stop failure")

	tests := []struct {
		name       string
		failAt     guestServiceOperation
		state      guestServiceState
		cause      error
		operations []guestServiceOperation
	}{
		{
			name:       "stop command failure",
			failAt:     guestServiceStop,
			cause:      failure,
			operations: []guestServiceOperation{guestServiceStop},
		},
		{
			name:   "state observation failure",
			failAt: guestServiceShow,
			cause:  failure,
			operations: []guestServiceOperation{
				guestServiceStop,
				guestServiceShow,
			},
		},
		{
			name:  "unclean stop",
			state: guestServiceLifecycleActiveState(),
			cause: errGuestServiceNotStopped,
			operations: []guestServiceOperation{
				guestServiceStop,
				guestServiceShow,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var operations []guestServiceOperation

			service := &guestServiceLifecycle{
				owned: true,
				execute: func(
					_ context.Context,
					operation guestServiceOperation,
				) (guestServiceState, error) {
					operations = append(operations, operation)

					if errors.Is(test.cause, failure) && operation == test.failAt {
						return guestServiceState{}, failure
					}

					if operation == guestServiceShow {
						return test.state, nil
					}

					return guestServiceState{}, nil
				},
			}

			err := service.Stop(t.Context())

			if !service.owned ||
				!errors.Is(err, errGuestServiceLifecycle) ||
				!errors.Is(err, test.cause) {
				t.Fatalf("stop failure: owned=%v err=%v", service.owned, err)
			}

			assertGuestServiceLifecycleOperations(
				t, operations, test.operations...,
			)
		})
	}
}

type guestServiceLifecycleContextKey struct{}

func TestGuestServiceLifecycleCleanupAfterCancellation(t *testing.T) {
	key := guestServiceLifecycleContextKey{}

	parent := context.WithValue(
		t.Context(),
		key,
		"cleanup value",
	)

	ctx, cancel := context.WithCancel(parent)
	cancel()

	var operations []guestServiceOperation

	service := &guestServiceLifecycle{
		owned: true,
		execute: func(
			cleanup context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			operations = append(operations, operation)

			if cleanup.Err() != nil {
				t.Fatal("cleanup inherited parent cancellation")
			}

			if cleanup.Value(key) != "cleanup value" {
				t.Fatal("cleanup lost originating context values")
			}

			deadline, ok := cleanup.Deadline()
			if !ok {
				t.Fatal("cleanup context has no deadline")
			}

			remaining := time.Until(deadline)

			if remaining <= 0 ||
				remaining > guestServiceLifecycleCleanupTimeout {
				t.Fatalf("unexpected cleanup deadline: %v", remaining)
			}

			if operation == guestServiceShow {
				return guestServiceLifecycleCleanState(), nil
			}

			return guestServiceState{}, nil
		},
	}

	err := service.Close(ctx)

	if err != nil || service.owned {
		t.Fatalf("cleanup: owned=%v err=%v", service.owned, err)
	}

	assertGuestServiceLifecycleOperations(
		t,
		operations,
		guestServiceStop,
		guestServiceShow,
	)
}

func TestGuestServiceLifecycleCloseUnowned(t *testing.T) {
	service := &guestServiceLifecycle{
		execute: func(
			context.Context,
			guestServiceOperation,
		) (guestServiceState, error) {
			t.Fatal("cleanup attempted to operate on an unowned service")

			return guestServiceState{}, nil
		},
	}

	for range 2 {
		if err := service.Close(t.Context()); err != nil {
			t.Fatalf("unowned cleanup failed: %v", err)
		}
	}
}

func TestGuestServiceLifecycleRecoveryCycle(t *testing.T) {
	var operations []guestServiceOperation

	service, err := prepareGuestServiceWith(
		t.Context(),
		func(
			_ context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			operations = append(operations, operation)

			if operation == guestServiceShow {
				return guestServiceLifecycleCleanState(), nil
			}

			return guestServiceState{}, nil
		},
	)
	if err != nil || service == nil {
		t.Fatalf("preparation failed: %v", err)
	}

	if err := service.Start(t.Context()); err != nil || !service.owned {
		t.Fatalf("initial start: owned=%v err=%v", service.owned, err)
	}

	if err := service.Authorize(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err := service.Stop(t.Context()); err != nil || service.owned {
		t.Fatalf("recovery stop: owned=%v err=%v", service.owned, err)
	}

	if err := service.Start(t.Context()); err != nil || !service.owned {
		t.Fatalf("recovery restart: owned=%v err=%v", service.owned, err)
	}

	if err := service.Authorize(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err := service.Stop(t.Context()); err != nil || service.owned {
		t.Fatalf("final stop: owned=%v err=%v", service.owned, err)
	}

	if err := service.Close(t.Context()); err != nil {
		t.Fatal(err)
	}

	assertGuestServiceLifecycleOperations(
		t,
		operations,
		guestServiceShow,
		guestServiceAuthorize,
		guestServiceShow,
		guestServiceStart,
		guestServiceAuthorize,
		guestServiceStop,
		guestServiceShow,
		guestServiceShow,
		guestServiceStart,
		guestServiceAuthorize,
		guestServiceStop,
		guestServiceShow,
	)
}

func TestGuestServiceLifecycleReauthorize(t *testing.T) {
	failure := errors.New("injected authorization failure")
	var operations []guestServiceOperation

	service := &guestServiceLifecycle{
		owned: true,
		execute: func(
			_ context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			operations = append(operations, operation)

			return guestServiceState{}, failure
		},
	}

	err := service.Authorize(t.Context())

	if !service.owned ||
		!errors.Is(err, errGuestServiceLifecycle) ||
		!errors.Is(err, failure) {
		t.Fatalf("authorization failure: owned=%v err=%v", service.owned, err)
	}

	assertGuestServiceLifecycleOperations(
		t, operations, guestServiceAuthorize,
	)
}

func TestGuestServiceLifecycleInvalidOwnership(t *testing.T) {
	execute := func(
		context.Context,
		guestServiceOperation,
	) (guestServiceState, error) {
		t.Fatal("invalid ownership reached command execution")

		return guestServiceState{}, nil
	}

	owned := &guestServiceLifecycle{
		owned:   true,
		execute: execute,
	}

	unowned := &guestServiceLifecycle{
		execute: execute,
	}

	if err := owned.Start(t.Context()); !errors.Is(
		err, errGuestServiceLifecycle,
	) {
		t.Fatalf("repeated start: %v", err)
	}

	if err := unowned.Stop(t.Context()); !errors.Is(
		err, errGuestServiceLifecycle,
	) {
		t.Fatalf("unowned stop: %v", err)
	}

	if !owned.owned || unowned.owned {
		t.Fatal("invalid operation changed service ownership")
	}
}

func TestGuestServiceLifecycleInvalidDependencies(t *testing.T) {
	service, err := prepareGuestServiceWith(t.Context(), nil)

	if service != nil || !errors.Is(err, errGuestServiceLifecycle) {
		t.Fatalf("invalid preparation dependencies: %v", err)
	}

	var missing *guestServiceLifecycle

	for _, operation := range []func(context.Context) error{
		missing.Authorize,
		missing.Start,
		missing.Stop,
		missing.Close,
	} {
		if err := operation(t.Context()); !errors.Is(
			err, errGuestServiceLifecycle,
		) {
			t.Fatalf("invalid lifecycle receiver: %v", err)
		}
	}

	invalid := &guestServiceLifecycle{}

	for _, operation := range []func(context.Context) error{
		invalid.Authorize,
		invalid.Start,
		invalid.Stop,
		invalid.Close,
	} {
		if err := operation(t.Context()); !errors.Is(
			err, errGuestServiceLifecycle,
		) {
			t.Fatalf("invalid lifecycle execution dependency: %v", err)
		}
	}
}
