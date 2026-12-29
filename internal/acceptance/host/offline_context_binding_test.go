package host

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestHostOfflineContextBindingQualifiedShutdown(t *testing.T) {
	f := newShutdownCompositionFixture(t)

	f.baseline.instanceID = hostOfflineContextTestInstance
	f.baseline.vmID = hostOfflineContextTestVM
	f.active.baseline = f.baseline

	coordinator := f.acquire()

	observation, err := coordinator.qualifiedOfflineShutdown()

	if observation != (hostOfflineShutdownObservation{}) ||
		!errors.Is(err, errInvalidHostOfflineContext) {
		t.Fatalf("premature qualification: %+v, %v", observation, err)
	}

	if _, err := coordinator.run(t.Context()); err != nil {
		t.Fatal(err)
	}

	observation, err = coordinator.qualifiedOfflineShutdown()

	want := hostOfflineShutdownObservation{
		expected: shutdownExpectation(f.active),
		ready:    f.ready,
		stopped: receipt.Receipt{
			Kind:          receipt.HostStopped,
			RunID:         compositionRunID,
			ConsoleSHA256: f.guest.ConsoleSHA256,
		},
		accepted: f.guest,
	}

	if err != nil || observation != want {
		t.Fatalf("qualified shutdown = %+v, err = %v", observation, err)
	}
}

func TestHostOfflineContextBindingFailedShutdown(t *testing.T) {
	f := newShutdownCompositionFixture(t)
	f.failAt = "correlate"

	coordinator := f.acquire()

	if _, err := coordinator.run(t.Context()); err == nil {
		t.Fatal("correlation failure accepted")
	}

	observation, err := coordinator.qualifiedOfflineShutdown()

	if observation != (hostOfflineShutdownObservation{}) ||
		!errors.Is(err, errInvalidHostOfflineContext) {
		t.Fatalf("failed shutdown exposed context: %+v, %v", observation, err)
	}
}

func hostOfflineContextBindingFixture(
	t *testing.T,
	mode profile.Mode,
) (
	hostOfflineContext,
	evidenceDestinations,
	hostOfflineShutdownObservation,
	hostOfflineEvidenceIdentity,
) {
	t.Helper()

	want := hostOfflineContextTestValue(mode)
	directory := t.TempDir()

	destinations := evidenceDestinations{
		workingDirectory: directory,
		consolePath:      filepath.Join(directory, want.consoleLog),
		filePath:         filepath.Join(directory, want.fileLog),
	}

	observation := hostOfflineShutdownObservation{
		expected: want.shutdown,
		ready:    want.ready,
		stopped:  want.stopped,
		accepted: want.accepted,
	}

	var digest [sha256.Size]byte

	for index := range digest {
		digest[index] = 0xaa
	}

	verified := hostOfflineEvidenceIdentity{
		instanceID:    want.shutdown.InstanceID,
		vmID:          want.shutdown.VMID,
		runtimeCount:  want.shutdown.RuntimeID,
		consoleDigest: digest,
		fileDigest:    want.fileDigest,
	}

	return want, destinations, observation, verified
}

func TestHostOfflineContextBindingValid(t *testing.T) {
	for _, mode := range []profile.Mode{
		profile.ModeStandard,
		profile.ModeCapacity,
	} {
		t.Run(string(mode), func(t *testing.T) {
			want, destinations, observation, verified :=
				hostOfflineContextBindingFixture(t, mode)

			value, err := hostOfflineContextFromShutdown(
				mode,
				want.capacity,
				destinations,
				observation,
				verified,
			)

			if err != nil || value != want {
				t.Fatalf("bound host context = %+v, err = %v", value, err)
			}
		})
	}
}

func TestHostOfflineContextBindingForeignEvidence(t *testing.T) {
	want, destinations, observation, verified :=
		hostOfflineContextBindingFixture(t, profile.ModeCapacity)

	foreign := verified
	foreign.vmID = "foreign"

	wrongDigest := verified
	wrongDigest.consoleDigest[0] ^= 1

	wrongRuntime := verified
	wrongRuntime.runtimeCount = 1

	for _, identity := range []hostOfflineEvidenceIdentity{
		{},
		foreign,
		wrongDigest,
		wrongRuntime,
	} {
		value, err := hostOfflineContextFromShutdown(
			want.mode,
			want.capacity,
			destinations,
			observation,
			identity,
		)

		if value != (hostOfflineContext{}) ||
			!errors.Is(err, errInvalidHostOfflineContext) {
			t.Fatalf("foreign host evidence accepted: %+v, %v", value, err)
		}
	}
}

func TestHostOfflineContextBindingRuntimeSequence(t *testing.T) {
	for _, mode := range []profile.Mode{
		profile.ModeStandard,
		profile.ModeCapacity,
	} {
		t.Run(string(mode), func(t *testing.T) {
			f := newHostRuntimeTestFixture(t, mode)
			operations := f.operations()
			ctx := t.Context()

			calls := 0

			operations.publishOfflineContext = func(
				observed context.Context,
				mode profile.Mode,
				baseline hostCapacityBaseline,
			) error {
				calls++

				if observed != ctx || mode != f.mode {
					t.Fatal("publication lost runtime context")
				}

				want := hostCapacityBaseline{}

				if mode == profile.ModeCapacity {
					want = f.baseline
				}

				if baseline != want {
					t.Fatal("publication lost capacity baseline")
				}

				if len(f.calls) == 0 ||
					f.calls[len(f.calls)-1] != "shutdown" {
					t.Fatal("context published before completed shutdown")
				}

				return f.step("offline-context")
			}

			err := runHostRuntime(
				ctx,
				mode,
				runtimeTestRunID,
				operations,
			)

			if err != nil || calls != 1 || f.cleanupRuns != 0 ||
				f.calls[len(f.calls)-1] != "offline-context" {
				t.Fatalf("context sequence: calls=%v cleanup=%d err=%v",
					f.calls, f.cleanupRuns, err)
			}
		})
	}
}

func TestHostOfflineContextBindingRuntimePublicationFailure(t *testing.T) {
	f := newHostRuntimeTestFixture(t, profile.ModeStandard)
	operations := f.operations()

	failure := errors.New("offline context publication failed")

	operations.publishOfflineContext = func(
		context.Context,
		profile.Mode,
		hostCapacityBaseline,
	) error {
		return failure
	}

	err := runHostRuntime(
		t.Context(),
		f.mode,
		runtimeTestRunID,
		operations,
	)

	if !errors.Is(err, failure) || f.cleanupRuns != 0 {
		t.Fatalf("publication failure lost: cleanup=%d err=%v", f.cleanupRuns, err)
	}
}

func TestHostOfflineContextBindingRuntimeCancellation(t *testing.T) {
	f := newHostRuntimeTestFixture(t, profile.ModeStandard)
	operations := f.operations()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.after = func(stage string) {
		if stage == "shutdown" {
			cancel()
		}
	}

	operations.publishOfflineContext = func(
		context.Context,
		profile.Mode,
		hostCapacityBaseline,
	) error {
		t.Fatal("cancelled runtime published offline context")
		return nil
	}

	err := runHostRuntime(ctx, f.mode, runtimeTestRunID, operations)

	if !errors.Is(err, context.Canceled) || f.cleanupRuns != 0 {
		t.Fatalf("post-shutdown cancellation lost: cleanup=%d err=%v", f.cleanupRuns, err)
	}
}

func TestHostOfflineContextBindingExistingDestination(t *testing.T) {
	destinations := hostReportDestinationFixture(t)

	path := filepath.Join(
		destinations.workingDirectory,
		"host-qualification.json",
	)

	// #nosec G703 -- Creates a fixed evidence fixture in a test-owned directory.
	if err := os.WriteFile(path, []byte("existing\n"), 0600); err != nil {
		t.Fatal(err)
	}

	for _, fresh := range []bool{true, false} {
		if err := validateHostReportDestinations(
			destinations, fresh,
		); !errors.Is(err, errEvidenceDestinationExists) {
			t.Fatalf("existing context destination accepted: %v", err)
		}
	}
}

func TestHostOfflineContextBindingDestinationCollision(t *testing.T) {
	destinations := hostReportDestinationFixture(t)

	destinations.filePath = filepath.Join(
		destinations.workingDirectory,
		"HOST-QUALIFICATION.JSON",
	)

	if err := validateHostReportDestinations(
		destinations, true,
	); !errors.Is(err, errEvidenceDestinationCollision) {
		t.Fatalf("context destination collision accepted: %v", err)
	}
}
