package guest

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestGuestServiceLifecycleCancelledBeforeOperation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	execute := func(
		context.Context,
		guestServiceOperation,
	) (guestServiceState, error) {
		t.Fatal("cancelled lifecycle reached command execution")

		return guestServiceState{}, nil
	}

	prepared, err := prepareGuestServiceWith(ctx, execute)
	if prepared != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled preparation: service=%v err=%v", prepared, err)
	}

	unowned := &guestServiceLifecycle{
		execute: execute,
	}

	owned := &guestServiceLifecycle{
		execute: execute,
		owned:   true,
	}

	for _, operation := range []func(context.Context) error{
		unowned.Start,
		owned.Stop,
		owned.Authorize,
	} {
		err := operation(ctx)
		if !errors.Is(err, errGuestServiceLifecycle) ||
			!errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled operation: %v", err)
		}
	}

	if unowned.owned || !owned.owned {
		t.Fatal("cancelled operation changed ownership")
	}
}

func TestGuestServiceLifecycleStopCancelledAfterObservation(
	t *testing.T,
) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var operations []guestServiceOperation

	service := &guestServiceLifecycle{
		owned: true,
		execute: func(
			_ context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			operations = append(operations, operation)

			if operation == guestServiceShow {
				if len(operations) == 2 {
					cancel()
				}

				return guestServiceLifecycleCleanState(), nil
			}

			return guestServiceState{}, nil
		},
	}

	err := service.Stop(ctx)

	if !service.owned ||
		service.closed ||
		!errors.Is(err, errGuestServiceLifecycle) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf(
			"cancelled stop: owned=%v closed=%v err=%v",
			service.owned, service.closed, err,
		)
	}

	// Cleanup retains an independent opportunity to verify the
	// terminal service state after cancellation.
	if err := service.Close(ctx); err != nil {
		t.Fatal(err)
	}

	if service.owned || !service.closed {
		t.Fatal("successful cleanup did not finalize ownership")
	}

	assertGuestServiceLifecycleOperations(
		t,
		operations,
		guestServiceStop,
		guestServiceShow,
		guestServiceStop,
		guestServiceShow,
	)
}

func TestGuestServiceLifecycleCleanupFailureAndRetry(t *testing.T) {
	failure := errors.New("injected cleanup failure")
	var operations []guestServiceOperation

	service := &guestServiceLifecycle{
		owned: true,
		execute: func(
			_ context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			operations = append(operations, operation)

			if len(operations) == 1 {
				return guestServiceState{}, failure
			}

			if operation == guestServiceShow {
				return guestServiceLifecycleCleanState(), nil
			}

			return guestServiceState{}, nil
		},
	}

	err := service.Close(t.Context())

	if !service.owned ||
		service.closed ||
		!errors.Is(err, errGuestServiceLifecycle) ||
		!errors.Is(err, failure) {
		t.Fatalf("failed cleanup: owned=%v err=%v", service.owned, err)
	}

	if err := service.Close(t.Context()); err != nil {
		t.Fatal(err)
	}

	if service.owned || !service.closed {
		t.Fatal("successful cleanup retry did not finalize ownership")
	}

	if err := service.Close(t.Context()); err != nil {
		t.Fatal(err)
	}

	assertGuestServiceLifecycleOperations(
		t,
		operations,
		guestServiceStop,
		guestServiceStop,
		guestServiceShow,
	)
}

func TestGuestServiceLifecycleCombinedOperationFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	failure := errors.New("injected lifecycle command failure")
	var operations []guestServiceOperation

	service := &guestServiceLifecycle{
		execute: func(
			_ context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			operations = append(operations, operation)

			if operation == guestServiceShow {
				return guestServiceLifecycleCleanState(), nil
			}

			cancel()

			return guestServiceState{}, failure
		},
	}

	err := service.Start(ctx)

	if !service.owned ||
		service.closed ||
		!errors.Is(err, errGuestServiceLifecycle) ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, failure) {
		t.Fatalf("combined start failure: owned=%v err=%v", service.owned, err)
	}

	assertGuestServiceLifecycleOperations(
		t,
		operations,
		guestServiceShow,
		guestServiceStart,
	)
}

func TestGuestServiceLifecycleInvalidContexts(t *testing.T) {
	var missing context.Context

	execute := func(
		context.Context,
		guestServiceOperation,
	) (guestServiceState, error) {
		t.Fatal("missing context reached command execution")

		return guestServiceState{}, nil
	}

	prepared, err := prepareGuestServiceWith(missing, execute)
	if prepared != nil || !errors.Is(err, errGuestServiceLifecycle) {
		t.Fatalf("missing preparation context: %v", err)
	}

	unowned := &guestServiceLifecycle{
		execute: execute,
	}

	owned := &guestServiceLifecycle{
		execute: execute,
		owned:   true,
	}

	for _, operation := range []func(context.Context) error{
		unowned.Start,
		unowned.Authorize,
		unowned.Close,
		owned.Stop,
		owned.Close,
	} {
		if err := operation(missing); !errors.Is(
			err, errGuestServiceLifecycle,
		) {
			t.Fatalf("missing lifecycle context: %v", err)
		}
	}

	if unowned.owned ||
		unowned.closed ||
		!owned.owned ||
		owned.closed {
		t.Fatal("invalid context changed lifecycle state")
	}
}

func TestGuestServiceLifecycleInconsistentNonObservation(t *testing.T) {
	service := &guestServiceLifecycle{
		owned: true,
		execute: func(
			context.Context,
			guestServiceOperation,
		) (guestServiceState, error) {
			return guestServiceLifecycleCleanState(), nil
		},
	}

	err := service.Authorize(t.Context())

	if !service.owned ||
		service.closed ||
		!errors.Is(err, errGuestServiceLifecycle) {
		t.Fatalf("inconsistent command result: %v", err)
	}
}

func TestGuestServiceLifecycleClosedHandle(t *testing.T) {
	service := &guestServiceLifecycle{
		execute: func(
			context.Context,
			guestServiceOperation,
		) (guestServiceState, error) {
			t.Fatal("closed lifecycle reached command execution")

			return guestServiceState{}, nil
		},
	}

	if err := service.Close(t.Context()); err != nil {
		t.Fatal(err)
	}

	if !service.closed || service.owned {
		t.Fatal("unowned cleanup did not finalize the handle")
	}

	for _, operation := range []func(context.Context) error{
		service.Authorize,
		service.Start,
		service.Stop,
	} {
		if err := operation(t.Context()); !errors.Is(
			err, errGuestServiceLifecycle,
		) {
			t.Fatalf("closed lifecycle accepted operation: %v", err)
		}
	}

	if err := service.Close(t.Context()); err != nil {
		t.Fatalf("repeated close: %v", err)
	}
}

func TestGuestServiceLifecycleExpiredCleanupParent(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	var operations []guestServiceOperation

	service := &guestServiceLifecycle{
		owned: true,
		execute: func(
			cleanup context.Context,
			operation guestServiceOperation,
		) (guestServiceState, error) {
			operations = append(operations, operation)

			if cleanup.Err() != nil {
				t.Fatal("cleanup inherited expired parent deadline")
			}

			deadline, ok := cleanup.Deadline()
			if !ok {
				t.Fatal("cleanup has no independent deadline")
			}

			remaining := time.Until(deadline)

			if remaining <= 0 ||
				remaining > guestServiceLifecycleCleanupTimeout {
				t.Fatalf("invalid cleanup deadline: %v", remaining)
			}

			if operation == guestServiceShow {
				return guestServiceLifecycleCleanState(), nil
			}

			return guestServiceState{}, nil
		},
	}

	if err := service.Close(ctx); err != nil {
		t.Fatal(err)
	}

	if service.owned || !service.closed {
		t.Fatal("cleanup did not establish a terminal lifecycle")
	}

	assertGuestServiceLifecycleOperations(
		t,
		operations,
		guestServiceStop,
		guestServiceShow,
	)
}
