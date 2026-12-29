package guest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

const (
	guestServiceNativeBindingSuccess = "hvc-service-native-success"
	guestServiceNativeBindingFailure = "hvc-service-native-failure"
)

// The test executable acts as a harmless native subprocess.
// No external service management command is invoked.
func TestGuestServiceNativeBindingChild(t *testing.T) {
	if len(os.Args) < 2 {
		return
	}

	mode := os.Args[len(os.Args)-1]

	if mode != guestServiceNativeBindingSuccess &&
		mode != guestServiceNativeBindingFailure {
		return
	}

	if _, err := io.WriteString(
		os.Stdout,
		"native stdout\n",
	); err != nil {
		os.Exit(91)
	}

	if _, err := io.WriteString(
		os.Stderr,
		"native stderr\n",
	); err != nil {
		os.Exit(92)
	}

	if mode == guestServiceNativeBindingFailure {
		os.Exit(7)
	}

	os.Exit(0)
}

func newGuestServiceNativeBindingSpec(
	t *testing.T,
	mode string,
	stdout io.Writer,
	stderr io.Writer,
) process.StreamSpec {
	t.Helper()

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	return process.StreamSpec{
		Executable: executable,
		Arguments: []string{
			"-test.run=^TestGuestServiceNativeBindingChild$",
			"--",
			mode,
		},
		WorkingDirectory: t.TempDir(),
		Stdout:           stdout,
		Stderr:           stderr,
		WaitDelay:        5 * time.Second,
	}
}

func TestGuestServiceNativeBindingSuccessfulExit(t *testing.T) {
	var stdout, stderr bytes.Buffer

	spec := newGuestServiceNativeBindingSpec(
		t,
		guestServiceNativeBindingSuccess,
		&stdout,
		&stderr,
	)

	starts := 0

	err := runGuestServiceProcessWith(
		t.Context(),
		10*time.Second,
		func(ctx context.Context) (guestServiceProcess, error) {
			starts++

			owned, err := startNativeGuestServiceCommand(ctx, spec)
			if err != nil {
				return owned, err
			}

			if _, ok := owned.(*process.Process); !ok {
				t.Error("native process ownership not transferred")
			}

			return owned, nil
		},
	)

	if err != nil || starts != 1 {
		t.Fatalf("native execution: starts=%d err=%v", starts, err)
	}

	if stdout.String() != "native stdout\n" ||
		stderr.String() != "native stderr\n" {
		t.Fatalf(
			"native streams: stdout=%q stderr=%q",
			stdout.String(), stderr.String(),
		)
	}
}

func TestGuestServiceNativeBindingUnsuccessfulExit(t *testing.T) {
	var stdout, stderr bytes.Buffer

	spec := newGuestServiceNativeBindingSpec(
		t,
		guestServiceNativeBindingFailure,
		&stdout,
		&stderr,
	)

	acquired := false

	err := runGuestServiceProcessWith(
		t.Context(),
		10*time.Second,
		func(ctx context.Context) (guestServiceProcess, error) {
			owned, err := startNativeGuestServiceCommand(ctx, spec)
			acquired = owned != nil && err == nil

			return owned, err
		},
	)

	if !acquired ||
		!errors.Is(err, errGuestServiceProcessFailed) {
		t.Fatalf(
			"unsuccessful exit: acquired=%v err=%v",
			acquired, err,
		)
	}

	if stdout.String() != "native stdout\n" ||
		stderr.String() != "native stderr\n" {
		t.Fatal("unsuccessful process streams were not preserved")
	}
}

func TestGuestServiceNativeBindingStartFailure(t *testing.T) {
	directory := t.TempDir()

	spec := process.StreamSpec{
		Executable: filepath.Join(
			directory,
			"nonexistent-service-executable",
		),
		WorkingDirectory: directory,
		Stdout:           io.Discard,
		Stderr:           io.Discard,
		WaitDelay:        5 * time.Second,
	}

	owned, err := startNativeGuestServiceCommand(
		t.Context(),
		spec,
	)

	if owned != nil || !errors.Is(err, process.ErrStartFailed) {
		t.Fatalf("start failure: owned=%v err=%v", owned, err)
	}
}

func TestGuestServiceNativeBindingInvalidSpec(t *testing.T) {
	owned, err := startNativeGuestServiceCommand(
		t.Context(),
		process.StreamSpec{},
	)

	if owned != nil || !errors.Is(err, process.ErrInvalidSpec) {
		t.Fatalf("invalid spec: owned=%v err=%v", owned, err)
	}
}

func TestGuestServiceNativeBindingCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	spec := newGuestServiceNativeBindingSpec(
		t,
		guestServiceNativeBindingSuccess,
		io.Discard,
		io.Discard,
	)

	owned, err := startNativeGuestServiceCommand(ctx, spec)

	if owned != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled acquisition: owned=%v err=%v", owned, err)
	}
}

func TestGuestServiceNativeBindingExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	spec := newGuestServiceNativeBindingSpec(
		t,
		guestServiceNativeBindingSuccess,
		io.Discard,
		io.Discard,
	)

	owned, err := startNativeGuestServiceCommand(ctx, spec)

	if owned != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired acquisition: owned=%v err=%v", owned, err)
	}
}

func TestGuestServiceNativeBindingMissingContext(t *testing.T) {
	var missing context.Context

	owned, err := startNativeGuestServiceCommand(
		missing,
		process.StreamSpec{},
	)

	if owned != nil ||
		!errors.Is(err, errGuestServiceCommandExecution) {
		t.Fatalf("missing context: owned=%v err=%v", owned, err)
	}
}

func TestGuestServiceNativeBindingWrapperInvalidCommand(t *testing.T) {
	state, err := runGuestServiceCommand(
		t.Context(),
		guestServiceShow,
		guestServiceExecutables{},
		newGuestServiceControllerTestStreams(t),
	)

	if state != (guestServiceState{}) ||
		!errors.Is(err, errGuestServiceCommandExecution) ||
		!errors.Is(err, errInvalidGuestServiceCommand) {
		t.Fatalf("invalid command: state=%+v err=%v", state, err)
	}
}

func TestGuestServiceNativeBindingWrapperCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	directory := t.TempDir()

	executables := guestServiceExecutables{
		sudo:      filepath.Join(directory, "absent-sudo"),
		systemctl: filepath.Join(directory, "absent-systemctl"),
	}

	state, err := runGuestServiceCommand(
		ctx,
		guestServiceStart,
		executables,
		newGuestServiceControllerTestStreams(t),
	)

	if state != (guestServiceState{}) ||
		!errors.Is(err, errGuestServiceCommandExecution) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled command: state=%+v err=%v", state, err)
	}
}

func TestGuestServiceNativeBindingWrapperMissingContext(t *testing.T) {
	var missing context.Context

	state, err := runGuestServiceCommand(
		missing,
		guestServiceShow,
		guestServiceExecutables{},
		guestServiceCommandStreams{},
	)

	if state != (guestServiceState{}) ||
		!errors.Is(err, errGuestServiceCommandExecution) {
		t.Fatalf("missing context: state=%+v err=%v", state, err)
	}
}
