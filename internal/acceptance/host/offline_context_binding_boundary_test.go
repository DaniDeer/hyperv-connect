package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/reportfile"
)

func TestHostOfflineContextBindingBoundaryPublication(t *testing.T) {
	want, destinations, observation, verified :=
		hostOfflineContextBindingFixture(t, profile.ModeCapacity)

	ctx := t.Context()

	err := publishBoundHostOfflineContext(
		ctx,
		want.mode,
		want.capacity,
		destinations,
		observation,
		verified,
	)
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(
		destinations.workingDirectory,
		hostOfflineContextFilename,
	)

	value, err := readHostOfflineContext(path)

	if err != nil || value != want {
		t.Fatalf("published context = %+v, %v", value, err)
	}

	verified.fileDigest[0] ^= 1

	err = publishBoundHostOfflineContext(
		ctx,
		want.mode,
		want.capacity,
		destinations,
		observation,
		verified,
	)

	if !errors.Is(err, reportfile.ErrExists) {
		t.Fatalf("existing evidence replaced: %v", err)
	}

	value, err = readHostOfflineContext(path)

	if err != nil || value != want {
		t.Fatalf("original context changed: %+v, %v", value, err)
	}
}

func TestHostOfflineContextBindingBoundaryCancelledPublication(t *testing.T) {
	want, destinations, observation, verified :=
		hostOfflineContextBindingFixture(t, profile.ModeStandard)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := publishBoundHostOfflineContext(
		ctx,
		want.mode,
		want.capacity,
		destinations,
		observation,
		verified,
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled publication accepted: %v", err)
	}

	entries, err := os.ReadDir(destinations.workingDirectory)

	if err != nil || len(entries) != 0 {
		t.Fatalf("cancelled publication left evidence: %v, %v", entries, err)
	}
}

func TestHostOfflineContextBindingBoundaryMissingContext(t *testing.T) {
	want, destinations, observation, verified :=
		hostOfflineContextBindingFixture(t, profile.ModeStandard)

	var missing context.Context

	err := publishBoundHostOfflineContext(
		missing,
		want.mode,
		want.capacity,
		destinations,
		observation,
		verified,
	)

	if !errors.Is(err, errInvalidHostOfflineContext) {
		t.Fatalf("missing context accepted: %v", err)
	}
}

func TestHostOfflineContextBindingBoundaryInvalidDestination(t *testing.T) {
	want, destinations, observation, verified :=
		hostOfflineContextBindingFixture(t, profile.ModeCapacity)

	destinations.filePath = filepath.Join(
		t.TempDir(),
		"foreign.jsonl",
	)

	value, err := hostOfflineContextFromShutdown(
		want.mode,
		want.capacity,
		destinations,
		observation,
		verified,
	)

	if value != (hostOfflineContext{}) ||
		!errors.Is(err, errInvalidHostOfflineContext) {
		t.Fatalf("unrelated destination accepted: %+v, %v", value, err)
	}
}

func TestHostOfflineContextBindingBoundaryInvalidMode(t *testing.T) {
	want, destinations, observation, verified :=
		hostOfflineContextBindingFixture(t, profile.ModeCapacity)

	value, err := hostOfflineContextFromShutdown(
		profile.ModeStandard,
		want.capacity,
		destinations,
		observation,
		verified,
	)

	if value != (hostOfflineContext{}) ||
		!errors.Is(err, errInvalidHostOfflineContext) {
		t.Fatalf("capacity baseline accepted in standard mode: %+v, %v", value, err)
	}
}

func TestHostOfflineContextBindingBoundaryShutdownFailure(t *testing.T) {
	f := newHostRuntimeTestFixture(t, profile.ModeStandard)
	operations := f.operations()
	f.failAt = "shutdown"

	operations.publishOfflineContext = func(
		context.Context,
		profile.Mode,
		hostCapacityBaseline,
	) error {
		t.Fatal("unsuccessful shutdown published offline context")
		return nil
	}

	err := runHostRuntime(
		t.Context(), f.mode, runtimeTestRunID, operations,
	)

	if !errors.Is(err, errRuntimeTestFailure) || f.cleanupRuns != 0 {
		t.Fatalf("shutdown failure changed ownership: cleanup=%d err=%v",
			f.cleanupRuns, err)
	}
}

func TestHostOfflineContextBindingBoundaryCombinedPublicationFailure(t *testing.T) {
	f := newHostRuntimeTestFixture(t, profile.ModeStandard)
	operations := f.operations()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	failure := errors.New("publication failure")

	operations.publishOfflineContext = func(
		context.Context,
		profile.Mode,
		hostCapacityBaseline,
	) error {
		cancel()
		return failure
	}

	err := runHostRuntime(ctx, f.mode, runtimeTestRunID, operations)

	if !errors.Is(err, failure) ||
		!errors.Is(err, context.Canceled) ||
		f.cleanupRuns != 0 {
		t.Fatalf("combined failure lost: cleanup=%d err=%v", f.cleanupRuns, err)
	}
}

func TestHostOfflineContextBindingBoundaryNativeOwnership(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	termination, err := newHostTermination(owned)
	if err != nil {
		t.Fatal(err)
	}

	operations, err := bindOwnedHostRuntimeOperations(
		owned,
		destinations,
		termination,
		input,
		output,
		unusedHostGuestAnnouncement(t),
	)
	if err != nil {
		t.Fatal(err)
	}

	if operations.publishOfflineContext == nil {
		t.Fatal("native runtime lacks offline context publication")
	}

	err = operations.publishOfflineContext(
		t.Context(),
		profile.ModeStandard,
		hostCapacityBaseline{},
	)

	if !errors.Is(err, errInvalidHostOfflineContext) {
		t.Fatalf("premature native publication accepted: %v", err)
	}

	_, err = os.Lstat(filepath.Join(
		destinations.workingDirectory,
		hostOfflineContextFilename,
	))

	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("premature native publication left evidence: %v", err)
	}

	if termination.cleanupStarted || termination.interruptAttempted {
		t.Fatal("publication changed process ownership")
	}
}

func TestHostOfflineContextBindingBoundaryInvalidCoordinator(t *testing.T) {
	for _, coordinator := range []*hostShutdownCoordinator{
		nil,
		{},
	} {
		value, err := coordinator.qualifiedOfflineShutdown()

		if value != (hostOfflineShutdownObservation{}) ||
			!errors.Is(err, errInvalidHostOfflineContext) {
			t.Fatalf("invalid coordinator accepted: %+v, %v", value, err)
		}
	}
}
