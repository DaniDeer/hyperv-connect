package guest

import (
	"context"
	"errors"
	"testing"
)

func TestGuestServiceNativeLifecyclePreparationAndOwnership(t *testing.T) {
	ctx := t.Context()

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

			if execution != ctx {
				t.Fatal("command context not preserved")
			}

			if resolutions != 1 {
				t.Fatal("command executed before coherent resolution")
			}

			if boundExecutables != executables ||
				boundStreams != streams {
				t.Fatal("native lifecycle binding changed")
			}

			if operation == guestServiceShow {
				return guestServiceLifecycleCleanState(), nil
			}

			return guestServiceState{}, nil
		},
	)

	if err != nil ||
		service == nil ||
		service.owned ||
		service.closed {
		t.Fatalf("native preparation: service=%v err=%v", service, err)
	}

	assertGuestServiceLifecycleOperations(
		t,
		operations,
		guestServiceShow,
		guestServiceAuthorize,
	)

	if err := service.Start(ctx); err != nil || !service.owned {
		t.Fatalf("native start: owned=%v err=%v", service.owned, err)
	}

	if err := service.Stop(ctx); err != nil || service.owned {
		t.Fatalf("native stop: owned=%v err=%v", service.owned, err)
	}

	if err := service.Close(ctx); err != nil {
		t.Fatal(err)
	}

	if !service.closed || resolutions != 1 {
		t.Fatal("native lifecycle did not finalize its binding")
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
}

func rejectGuestServiceNativeLifecycleCommand(
	t *testing.T,
) guestServiceLifecycleCommand {
	t.Helper()

	return func(
		context.Context,
		guestServiceOperation,
		guestServiceExecutables,
		guestServiceCommandStreams,
	) (guestServiceState, error) {
		t.Fatal("unexpected native service command execution")

		return guestServiceState{}, nil
	}
}

func TestGuestServiceNativeLifecycleResolutionFailure(t *testing.T) {
	failure := errors.New("injected executable resolution failure")
	resolutions := 0

	service, err := prepareNativeGuestServiceWith(
		t.Context(),
		newGuestServiceControllerTestStreams(t),
		func(
			context.Context,
		) (guestServiceExecutables, error) {
			resolutions++

			return guestServiceControllerTestExecutables(), failure
		},
		rejectGuestServiceNativeLifecycleCommand(t),
	)

	if service != nil ||
		resolutions != 1 ||
		!errors.Is(err, errGuestServiceLifecycle) ||
		!errors.Is(err, failure) {
		t.Fatalf(
			"resolution failure: service=%v resolutions=%d err=%v",
			service, resolutions, err,
		)
	}
}

func TestGuestServiceNativeLifecycleInvalidResolution(t *testing.T) {
	tests := []guestServiceExecutables{
		{},
		{sudo: "/usr/bin/sudo"},
		{systemctl: "/usr/bin/systemctl"},
		{
			sudo:      "sudo",
			systemctl: "/usr/bin/systemctl",
		},
		{
			sudo:      "/usr/bin/sudo",
			systemctl: "/usr/bin/other",
		},
	}

	for _, executables := range tests {
		service, err := prepareNativeGuestServiceWith(
			t.Context(),
			newGuestServiceControllerTestStreams(t),
			func(
				context.Context,
			) (guestServiceExecutables, error) {
				return executables, nil
			},
			rejectGuestServiceNativeLifecycleCommand(t),
		)

		if service != nil ||
			!errors.Is(err, errGuestServiceLifecycle) ||
			!errors.Is(err, errInvalidGuestServiceCommand) {
			t.Fatalf(
				"invalid resolution: executables=%+v service=%v err=%v",
				executables, service, err,
			)
		}
	}
}

func TestGuestServiceNativeLifecycleCancelledBeforeResolve(
	t *testing.T,
) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	service, err := prepareNativeGuestServiceWith(
		ctx,
		newGuestServiceControllerTestStreams(t),
		func(
			context.Context,
		) (guestServiceExecutables, error) {
			t.Fatal("cancelled preparation reached executable resolution")

			return guestServiceExecutables{}, nil
		},
		rejectGuestServiceNativeLifecycleCommand(t),
	)

	if service != nil ||
		!errors.Is(err, errGuestServiceLifecycle) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled preparation: service=%v err=%v", service, err)
	}
}

func TestGuestServiceNativeLifecycleCancelledAfterResolve(
	t *testing.T,
) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	resolutions := 0

	service, err := prepareNativeGuestServiceWith(
		ctx,
		newGuestServiceControllerTestStreams(t),
		func(
			context.Context,
		) (guestServiceExecutables, error) {
			resolutions++
			cancel()

			return guestServiceControllerTestExecutables(), nil
		},
		rejectGuestServiceNativeLifecycleCommand(t),
	)

	if service != nil ||
		resolutions != 1 ||
		!errors.Is(err, errGuestServiceLifecycle) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled resolution: service=%v err=%v", service, err)
	}
}

func TestGuestServiceNativeLifecycleCombinedResolutionFailure(
	t *testing.T,
) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	failure := errors.New("injected native resolution failure")

	service, err := prepareNativeGuestServiceWith(
		ctx,
		newGuestServiceControllerTestStreams(t),
		func(
			context.Context,
		) (guestServiceExecutables, error) {
			cancel()

			return guestServiceExecutables{}, failure
		},
		rejectGuestServiceNativeLifecycleCommand(t),
	)

	if service != nil ||
		!errors.Is(err, errGuestServiceLifecycle) ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, failure) {
		t.Fatalf("combined resolution failure: service=%v err=%v", service, err)
	}
}

func TestGuestServiceNativeLifecyclePreparationFailure(t *testing.T) {
	failure := errors.New("injected native preparation failure")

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
			name:       "already running",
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

			service, err := prepareNativeGuestServiceWith(
				t.Context(),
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

					if errors.Is(test.cause, failure) &&
						operation == test.failAt {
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
				t.Fatalf("native preparation failure: service=%v err=%v", service, err)
			}

			assertGuestServiceLifecycleOperations(
				t, operations, test.operations...,
			)
		})
	}
}

func TestGuestServiceNativeLifecycleInvalidStreams(t *testing.T) {
	streams := newGuestServiceControllerTestStreams(t)

	missingInput := streams
	missingInput.input = nil

	missingOutput := streams
	missingOutput.output = nil

	missingDiagnostics := streams
	missingDiagnostics.diagnostics = nil

	for _, invalid := range []guestServiceCommandStreams{
		missingInput,
		missingOutput,
		missingDiagnostics,
	} {
		service, err := prepareNativeGuestServiceWith(
			t.Context(),
			invalid,
			func(
				context.Context,
			) (guestServiceExecutables, error) {
				t.Fatal("invalid streams reached executable resolution")

				return guestServiceExecutables{}, nil
			},
			rejectGuestServiceNativeLifecycleCommand(t),
		)

		if service != nil ||
			!errors.Is(err, errGuestServiceLifecycle) ||
			!errors.Is(err, errGuestServiceCommandExecution) {
			t.Fatalf("invalid streams: service=%v err=%v", service, err)
		}
	}
}

func TestGuestServiceNativeLifecycleNativeCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	service, err := prepareNativeGuestService(
		ctx,
		newGuestServiceControllerTestStreams(t),
	)

	if service != nil ||
		!errors.Is(err, errGuestServiceLifecycle) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled native preparation: service=%v err=%v", service, err)
	}
}

func TestGuestServiceNativeLifecycleNativeInvalidStreams(t *testing.T) {
	service, err := prepareNativeGuestService(
		t.Context(),
		guestServiceCommandStreams{},
	)

	if service != nil ||
		!errors.Is(err, errGuestServiceLifecycle) ||
		!errors.Is(err, errGuestServiceCommandExecution) {
		t.Fatalf("invalid native streams: service=%v err=%v", service, err)
	}
}

func TestGuestServiceNativeLifecycleInvalidDependencies(t *testing.T) {
	var missing context.Context

	streams := newGuestServiceControllerTestStreams(t)

	resolve := func(
		context.Context,
	) (guestServiceExecutables, error) {
		t.Fatal("invalid dependencies reached executable resolution")

		return guestServiceExecutables{}, nil
	}

	execute := rejectGuestServiceNativeLifecycleCommand(t)

	tests := []struct {
		ctx     context.Context
		resolve guestServiceLifecycleResolve
		execute guestServiceLifecycleCommand
	}{
		{
			ctx:     missing,
			resolve: resolve,
			execute: execute,
		},
		{
			ctx:     t.Context(),
			execute: execute,
		},
		{
			ctx:     t.Context(),
			resolve: resolve,
		},
	}

	for _, test := range tests {
		service, err := prepareNativeGuestServiceWith(
			test.ctx,
			streams,
			test.resolve,
			test.execute,
		)

		if service != nil ||
			!errors.Is(err, errGuestServiceLifecycle) {
			t.Fatalf("invalid dependencies: service=%v err=%v", service, err)
		}
	}
}
