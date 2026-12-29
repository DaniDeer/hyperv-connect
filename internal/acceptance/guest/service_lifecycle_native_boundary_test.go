package guest

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func TestGuestServiceNativeLifecycleExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	service, err := prepareNativeGuestServiceWith(
		ctx,
		newGuestServiceControllerTestStreams(t),
		func(
			context.Context,
		) (guestServiceExecutables, error) {
			t.Fatal("expired context reached executable resolution")

			return guestServiceExecutables{}, nil
		},
		rejectGuestServiceNativeLifecycleCommand(t),
	)

	if service != nil ||
		!errors.Is(err, errGuestServiceLifecycle) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired native preparation: service=%v err=%v", service, err)
	}
}

func TestGuestServiceNativeLifecycleClosedStreams(t *testing.T) {
	streams := newGuestServiceControllerTestStreams(t)
	closed := newGuestServiceControllerClosedFile(t)

	closedInput := streams
	closedInput.input = closed

	closedOutput := streams
	closedOutput.output = closed

	closedDiagnostics := streams
	closedDiagnostics.diagnostics = closed

	for _, invalid := range []guestServiceCommandStreams{
		closedInput,
		closedOutput,
		closedDiagnostics,
	} {
		service, err := prepareNativeGuestServiceWith(
			t.Context(),
			invalid,
			func(
				context.Context,
			) (guestServiceExecutables, error) {
				t.Fatal("closed stream reached executable resolution")

				return guestServiceExecutables{}, nil
			},
			rejectGuestServiceNativeLifecycleCommand(t),
		)

		if service != nil ||
			!errors.Is(err, errGuestServiceLifecycle) ||
			!errors.Is(err, errGuestServiceCommandExecution) ||
			!errors.Is(err, os.ErrClosed) {
			t.Fatalf("closed native streams: service=%v err=%v", service, err)
		}
	}
}

// The native binding must forward the current operation context,
// not retain the preparation context for later cleanup operations.
func TestGuestServiceNativeLifecycleIndependentCleanupContext(
	t *testing.T,
) {
	key := guestServiceLifecycleContextKey{}

	parent := context.WithValue(
		t.Context(),
		key,
		"native cleanup value",
	)

	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	streams := newGuestServiceControllerTestStreams(t)
	executables := guestServiceControllerTestExecutables()

	resolutions := 0

	var operations []guestServiceOperation

	service, err := prepareNativeGuestServiceWith(
		ctx,
		streams,
		func(
			resolution context.Context,
		) (guestServiceExecutables, error) {
			resolutions++

			if resolution != ctx {
				t.Fatal("resolution context not preserved")
			}

			return executables, nil
		},
		func(
			execution context.Context,
			operation guestServiceOperation,
			boundExecutables guestServiceExecutables,
			boundStreams guestServiceCommandStreams,
		) (guestServiceState, error) {
			operations = append(operations, operation)

			if boundExecutables != executables ||
				boundStreams != streams {
				t.Fatal("native cleanup changed the bound dependencies")
			}

			if execution.Err() != nil {
				t.Fatal("native command received a cancelled context")
			}

			if execution.Value(key) != "native cleanup value" {
				t.Fatal("native command lost originating context values")
			}

			if len(operations) > 4 {
				deadline, ok := execution.Deadline()
				if !ok {
					t.Fatal("native cleanup has no independent deadline")
				}

				remaining := time.Until(deadline)

				if remaining <= 0 ||
					remaining > guestServiceLifecycleCleanupTimeout {
					t.Fatalf("invalid cleanup deadline: %v", remaining)
				}
			} else if execution != ctx {
				t.Fatal("normal execution context not preserved")
			}

			if operation == guestServiceShow {
				return guestServiceLifecycleCleanState(), nil
			}

			return guestServiceState{}, nil
		},
	)
	if err != nil || service == nil {
		t.Fatalf("native preparation: service=%v err=%v", service, err)
	}

	if err := service.Start(ctx); err != nil {
		t.Fatal(err)
	}

	if !service.owned {
		t.Fatal("native lifecycle did not acquire service responsibility")
	}

	cancel()

	if err := service.Close(ctx); err != nil {
		t.Fatal(err)
	}

	if service.owned ||
		!service.closed ||
		resolutions != 1 {
		t.Fatalf(
			"native cleanup: owned=%v closed=%v resolutions=%d",
			service.owned, service.closed, resolutions,
		)
	}

	assertGuestServiceLifecycleOperations(
		t,
		operations,
		guestServiceShow,
		guestServiceAuthorize,
		guestServiceShow,
		guestServiceStart,
		guestServiceStop,
		guestServiceShow,
	)

	for _, file := range []*os.File{
		streams.input,
		streams.output,
		streams.diagnostics,
	} {
		if _, err := file.Stat(); err != nil {
			t.Fatalf("native cleanup closed a borrowed file: %v", err)
		}
	}
}

func TestGuestServiceNativeLifecycleCancelledAuthorization(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var operations []guestServiceOperation

	service, err := prepareNativeGuestServiceWith(
		ctx,
		newGuestServiceControllerTestStreams(t),
		func(
			context.Context,
		) (guestServiceExecutables, error) {
			return guestServiceControllerTestExecutables(), nil
		},
		func(
			_ context.Context,
			operation guestServiceOperation,
			_ guestServiceExecutables,
			_ guestServiceCommandStreams,
		) (guestServiceState, error) {
			operations = append(operations, operation)

			if operation == guestServiceShow {
				return guestServiceLifecycleCleanState(), nil
			}

			cancel()

			return guestServiceState{}, nil
		},
	)

	if service != nil ||
		!errors.Is(err, errGuestServiceLifecycle) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled authorization: service=%v err=%v", service, err)
	}

	assertGuestServiceLifecycleOperations(
		t,
		operations,
		guestServiceShow,
		guestServiceAuthorize,
	)
}

func TestGuestServiceNativeLifecycleIndependentBindings(t *testing.T) {
	first := guestServiceExecutables{
		sudo:      "/opt/first/sudo",
		systemctl: "/opt/first/systemctl",
	}

	second := guestServiceExecutables{
		sudo:      "/opt/second/sudo",
		systemctl: "/opt/second/systemctl",
	}

	firstStreams := newGuestServiceControllerTestStreams(t)
	secondStreams := newGuestServiceControllerTestStreams(t)

	bindings := []struct {
		executables guestServiceExecutables
		streams     guestServiceCommandStreams
		operations  int
	}{
		{
			executables: first,
			streams:     firstStreams,
		},
		{
			executables: second,
			streams:     secondStreams,
		},
	}

	ctx := t.Context()

	services := make([]*guestServiceLifecycle, 0, len(bindings))

	resolutions := 0

	for index := range bindings {
		binding := &bindings[index]

		service, err := prepareNativeGuestServiceWith(
			ctx,
			binding.streams,
			func(
				context.Context,
			) (guestServiceExecutables, error) {
				resolutions++

				return binding.executables, nil
			},
			func(
				_ context.Context,
				operation guestServiceOperation,
				executables guestServiceExecutables,
				streams guestServiceCommandStreams,
			) (guestServiceState, error) {
				binding.operations++

				if executables != binding.executables ||
					streams != binding.streams {
					t.Fatal("independent lifecycle bindings were mixed")
				}

				if operation == guestServiceShow {
					return guestServiceLifecycleCleanState(), nil
				}

				return guestServiceState{}, nil
			},
		)

		if err != nil || service == nil {
			t.Fatalf("independent preparation: %v", err)
		}

		services = append(services, service)
	}

	for _, service := range services {
		if err := service.Authorize(ctx); err != nil {
			t.Fatal(err)
		}

		if err := service.Close(ctx); err != nil {
			t.Fatal(err)
		}
	}

	if resolutions != 2 {
		t.Fatalf("unexpected resolution count: %d", resolutions)
	}

	for _, binding := range bindings {
		if binding.operations != 3 {
			t.Fatalf("unexpected operation count: %d", binding.operations)
		}
	}
}
