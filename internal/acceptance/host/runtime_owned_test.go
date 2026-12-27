package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/hostevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/shutdown"
)

func unusedHostGuestAnnouncement(
	t *testing.T,
) hostGuestAnnouncement {
	t.Helper()

	return func(context.Context, <-chan struct{}) error {
		t.Fatal("unexpected guest announcement")
		return nil
	}
}

func TestOwnedHostRuntimeBindingValid(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	termination, err := newHostTermination(owned)
	if err != nil {
		t.Fatal(err)
	}

	operations, err := bindOwnedHostRuntimeOperations(
		owned, destinations, termination, input, output,
		unusedHostGuestAnnouncement(t),
	)

	if err != nil ||
		!operations.valid(profile.ModeStandard) ||
		!operations.valid(profile.ModeCapacity) {
		t.Fatalf("runtime binding failed: %v", err)
	}

	if operations.done != owned.process.Done() {
		t.Fatal("runtime binding lost process identity")
	}

	if termination.interruptAttempted || termination.cleanupStarted {
		t.Fatal("binding performed termination")
	}

	if _, err := owned.console.Stat(); err != nil {
		t.Fatal("binding released console evidence")
	}

	if err := operations.waitForListener(t.Context()); err == nil {
		t.Fatal("listener observation accepted an exited process")
	}

	if termination.cleanupStarted {
		t.Fatal("readiness observation performed cleanup")
	}
}

func TestOwnedHostRuntimeBindingAnnouncement(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	termination, err := newHostTermination(owned)
	if err != nil {
		t.Fatal(err)
	}

	calls := 0
	expectedErr := errors.New("announcement failed")
	ctx := t.Context()

	operations, err := bindOwnedHostRuntimeOperations(
		owned, destinations, termination, input, output,
		func(observed context.Context, done <-chan struct{}) error {
			calls++

			if observed != ctx || done != owned.process.Done() {
				t.Fatal("announcement lost context or process identity")
			}

			return expectedErr
		},
	)

	if err != nil || calls != 0 {
		t.Fatalf("announcement binding: calls=%d err=%v", calls, err)
	}

	if err := operations.announceGuest(ctx); !errors.Is(err, expectedErr) ||
		calls != 1 {
		t.Fatalf("announcement: calls=%d err=%v", calls, err)
	}
}

func TestOwnedHostRuntimeBindingInvalid(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	termination, err := newHostTermination(owned)
	if err != nil {
		t.Fatal(err)
	}

	operations, err := bindOwnedHostRuntimeOperations(
		owned, destinations, termination, input, output, nil,
	)

	if err == nil || operations.valid(profile.ModeStandard) {
		t.Fatal("missing announcement accepted")
	}

	destinations.consolePath = filepath.Join(
		destinations.workingDirectory,
		"unrelated.jsonl",
	)

	operations, err = bindOwnedHostRuntimeOperations(
		owned, destinations, termination, input, output,
		unusedHostGuestAnnouncement(t),
	)

	if err == nil ||
		operations.valid(profile.ModeStandard) ||
		termination.cleanupStarted {
		t.Fatal("invalid binding performed operations")
	}
}

func TestOwnedHostRuntimeOwnershipTransfer(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	termination, err := newHostTermination(owned)
	if err != nil {
		t.Fatal(err)
	}

	// Observe cleanup through the original termination object.
	originalWait := termination.operations.wait
	waits := 0

	termination.operations.wait = func(
		ctx context.Context,
	) (process.ExitResult, error) {
		waits++
		return originalWait(ctx)
	}

	operations, err := bindOwnedHostRuntimeOperations(
		owned, destinations, termination, input, output,
		unusedHostGuestAnnouncement(t),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	verify := func(
		string, string, hostevidence.ShutdownExpectation,
	) (hostevidence.VerifiedHostShutdownEvidence, error) {
		t.Fatal("cancelled shutdown performed final verification")
		return hostevidence.VerifiedHostShutdownEvidence{}, nil
	}

	err = operations.shutdown(ctx, runtimeTestRunID, verify)

	if !errors.Is(err, context.Canceled) ||
		!termination.cleanupStarted ||
		waits != 1 {
		t.Fatalf("ownership transfer: cleanup=%t waits=%d err=%v",
			termination.cleanupStarted, waits, err)
	}

	if _, err := owned.console.Stat(); err == nil {
		t.Fatal("shutdown did not release console evidence")
	}
}

func TestOwnedHostRuntimeTransferredConstructionFailure(t *testing.T) {
	for _, invalidRun := range []bool{false, true} {
		t.Run(map[bool]string{
			false: "missing_verifier",
			true:  "invalid_run",
		}[invalidRun], func(t *testing.T) {
			owned, destinations := ownedShutdownFixture(t)
			input, output := unusedOwnedShutdownIO(t)

			termination, err := newHostTermination(owned)
			if err != nil {
				t.Fatal(err)
			}

			runID := runtimeTestRunID
			var verify hostShutdownFinalVerifier

			if invalidRun {
				runID = "invalid"
				verify = hostevidence.VerifyHostShutdownEvidence
			}

			result, err := coordinateOwnedHostShutdownWithTermination(
				t.Context(), runID, owned, destinations,
				termination, input, output, verify,
			)

			if err == nil ||
				!termination.cleanupStarted ||
				result.HostEvidence().RuntimeCount() != 0 {
				t.Fatalf("construction failure: cleanup=%t err=%v",
					termination.cleanupStarted, err)
			}

			if invalidRun && !errors.Is(err, shutdown.ErrInvalidRunIdentity) {
				t.Fatalf("invalid run error: %v", err)
			}

			if _, err := owned.console.Stat(); err == nil {
				t.Fatal("construction failure leaked console evidence")
			}
		})
	}
}

func TestOwnedHostRuntimeRejectsUnrelatedTermination(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	other := requireHostTermination(t, hostTerminationOperations{
		done:      make(chan struct{}),
		interrupt: unexpectedHostTerminationOperation(t),
		wait: func(context.Context) (process.ExitResult, error) {
			t.Fatal("unrelated process observed")
			return process.ExitResult{}, nil
		},
		kill: unexpectedHostTerminationOperation(t),
	})

	operations, err := bindOwnedHostRuntimeOperations(
		owned, destinations, other, input, output,
		unusedHostGuestAnnouncement(t),
	)

	if err == nil || operations.valid(profile.ModeStandard) {
		t.Fatal("unrelated termination accepted by runtime binding")
	}

	_, err = coordinateOwnedHostShutdownWithTermination(
		t.Context(), runtimeTestRunID, owned, destinations,
		other, input, output, hostevidence.VerifyHostShutdownEvidence,
	)

	if err == nil || other.cleanupStarted {
		t.Fatal("unrelated termination accepted by shutdown")
	}

	if _, err := owned.console.Stat(); err != nil {
		t.Fatal("rejected transfer released console evidence")
	}
}

func TestOwnedHostRuntimePrematureExitCleanup(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	err := runOwnedHostRuntime(
		t.Context(), profile.ModeStandard, runtimeTestRunID,
		owned, destinations, input, output,
		unusedHostGuestAnnouncement(t),
	)

	if !errors.Is(err, errHostTerminationProcessExited) {
		t.Fatalf("premature process exit: %v", err)
	}

	if _, err := owned.console.Stat(); err == nil {
		t.Fatal("runtime failure leaked console evidence")
	}

	if _, err := os.Stat(destinations.consolePath); err != nil {
		t.Fatalf("runtime cleanup removed evidence: %v", err)
	}
}

func TestOwnedHostRuntimeBindingFailureCleanup(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	err := runOwnedHostRuntime(
		t.Context(), profile.ModeCapacity, runtimeTestRunID,
		owned, destinations, input, output, nil,
	)

	if err == nil {
		t.Fatal("invalid runtime binding accepted")
	}

	if _, err := owned.console.Stat(); err == nil {
		t.Fatal("runtime binding failure leaked console evidence")
	}
}
