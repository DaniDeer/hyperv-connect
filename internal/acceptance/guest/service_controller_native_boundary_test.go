package guest

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

// Cancellation after native acquisition must be handled by the
// qualified process lifecycle, which owns the acquired process.
func TestGuestServiceNativeBindingCancellationAfterAcquisition(
	t *testing.T,
) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	spec := newGuestServiceNativeBindingSpec(
		t,
		guestServiceNativeBindingSuccess,
		io.Discard,
		io.Discard,
	)

	var acquired *process.Process

	err := runGuestServiceProcessWith(
		ctx,
		10*time.Second,
		func(execution context.Context) (guestServiceProcess, error) {
			owned, err := startNativeGuestServiceCommand(
				execution,
				spec,
			)
			if err != nil {
				return owned, err
			}

			var ok bool

			acquired, ok = owned.(*process.Process)
			if !ok {
				t.Error("native process ownership not transferred")
			}

			cancel()

			return owned, nil
		},
	)

	if acquired == nil ||
		!errors.Is(err, errGuestServiceProcessFailed) ||
		!errors.Is(err, context.Canceled) ||
		errors.Is(err, errGuestServiceProcessCleanupFailed) {
		t.Fatalf(
			"cancelled native acquisition: acquired=%v err=%v",
			acquired, err,
		)
	}

	select {
	case <-acquired.Done():
	default:
		t.Fatal("acquired process has no observed terminal state")
	}
}

// Native command acquisition failures must survive every
// abstraction boundary without publishing a service state.
func TestGuestServiceNativeBindingWrapperStartFailure(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux service executable path contract")
	}

	directory := t.TempDir()

	executables := guestServiceExecutables{
		sudo:      filepath.Join(directory, "sudo"),
		systemctl: filepath.Join(directory, "systemctl"),
	}

	if _, err := newGuestServiceCommand(
		guestServiceShow,
		executables,
	); err != nil {
		t.Fatalf("invalid acquisition fixture: %v", err)
	}

	state, err := runGuestServiceCommand(
		t.Context(),
		guestServiceShow,
		executables,
		newGuestServiceControllerTestStreams(t),
	)

	if state != (guestServiceState{}) ||
		!errors.Is(err, errGuestServiceCommandExecution) ||
		!errors.Is(err, errGuestServiceProcessFailed) ||
		!errors.Is(err, process.ErrStartFailed) {
		t.Fatalf(
			"native wrapper acquisition failure: state=%+v err=%v",
			state, err,
		)
	}
}

// Invalid borrowed streams must be rejected before attempting
// process acquisition, even through the native command wrapper.
func TestGuestServiceNativeBindingWrapperInvalidStreams(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux service executable path contract")
	}

	directory := t.TempDir()

	executables := guestServiceExecutables{
		sudo:      filepath.Join(directory, "sudo"),
		systemctl: filepath.Join(directory, "systemctl"),
	}

	if _, err := newGuestServiceCommand(
		guestServiceAuthorize,
		executables,
	); err != nil {
		t.Fatalf("invalid stream fixture: %v", err)
	}

	state, err := runGuestServiceCommand(
		t.Context(),
		guestServiceAuthorize,
		executables,
		guestServiceCommandStreams{},
	)

	if state != (guestServiceState{}) ||
		!errors.Is(err, errGuestServiceCommandExecution) ||
		errors.Is(err, errInvalidGuestServiceCommand) ||
		errors.Is(err, errGuestServiceProcessFailed) ||
		errors.Is(err, process.ErrStartFailed) ||
		errors.Is(err, process.ErrInvalidSpec) {
		t.Fatalf(
			"native wrapper invalid streams: state=%+v err=%v",
			state, err,
		)
	}
}
