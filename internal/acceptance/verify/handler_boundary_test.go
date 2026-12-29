package verify

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestOfflineVerificationBoundaryInvalidSettings(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*profile.VerifyProfile)
	}{
		{
			"missing artifact directory",
			func(value *profile.VerifyProfile) {
				value.ArtifactDirectory = ""
			},
		},
		{
			"relative host directory",
			func(value *profile.VerifyProfile) {
				value.HostEvidenceDirectory = "relative-host"
			},
		},
		{
			"noncanonical guest directory",
			func(value *profile.VerifyProfile) {
				value.GuestEvidenceDirectory += string(filepath.Separator) + "."
			},
		},
		{
			"control character",
			func(value *profile.VerifyProfile) {
				value.ArtifactDirectory += "\x00"
			},
		},
		{
			"short revision",
			func(value *profile.VerifyProfile) {
				value.ExpectedRevision = "abc123"
			},
		},
		{
			"invalid revision",
			func(value *profile.VerifyProfile) {
				value.ExpectedRevision = strings.Repeat("z", 40)
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			f := newOfflineVerificationTestFixture(t, profile.ModeStandard)

			test.mutate(&f.settings)

			err := f.run(t, t.Context())

			if !errors.Is(err, errInvalidOfflineVerification) ||
				len(f.calls) != 0 {
				t.Fatalf("invalid settings accepted: %v, %v", f.calls, err)
			}
		})
	}
}

func TestOfflineVerificationBoundarySharedDirectory(t *testing.T) {
	f := newOfflineVerificationTestFixture(t, profile.ModeStandard)

	f.settings.HostEvidenceDirectory = f.settings.ArtifactDirectory
	f.settings.GuestEvidenceDirectory = f.settings.ArtifactDirectory
	f.settings.ExpectedRevision = strings.Repeat("B", 40)

	if err := f.run(t, t.Context()); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(f.calls, offlineVerificationTestSequence) {
		t.Fatalf("unexpected verification sequence: %v", f.calls)
	}
}

func TestOfflineVerificationBoundaryExpiredDeadline(t *testing.T) {
	f := newOfflineVerificationTestFixture(t, profile.ModeStandard)

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	err := f.run(t, ctx)

	if !errors.Is(err, context.DeadlineExceeded) ||
		len(f.calls) != 0 {
		t.Fatalf("expired verification executed: %v, %v", f.calls, err)
	}
}

type offlineVerificationExpiredNotificationContext struct {
	context.Context
	deadline time.Time
}

func (ctx offlineVerificationExpiredNotificationContext) Deadline() (time.Time, bool) {
	return ctx.deadline, true
}

func TestOfflineVerificationBoundaryDelayedDeadlineNotification(t *testing.T) {
	f := newOfflineVerificationTestFixture(t, profile.ModeCapacity)

	ctx := offlineVerificationExpiredNotificationContext{
		Context:  t.Context(),
		deadline: time.Now().Add(-time.Second),
	}

	err := f.run(t, ctx)

	if !errors.Is(err, context.DeadlineExceeded) ||
		len(f.calls) != 0 {
		t.Fatalf("expired verification accepted: %v, %v", f.calls, err)
	}
}

func TestOfflineVerificationBoundaryInvalidMatchingReceipt(t *testing.T) {
	f := newOfflineVerificationTestFixture(t, profile.ModeStandard)

	// Equality alone must never establish a valid completion.
	f.guest.completion.Counters = receipt.Counters{}
	f.host.completion = f.guest.completion

	err := f.run(t, t.Context())

	if !errors.Is(err, receipt.ErrReceiptMismatch) ||
		!errors.Is(err, errOfflineVerification) {
		t.Fatalf("invalid matching receipts accepted: %v", err)
	}
}

func TestOfflineVerificationBoundaryGuestFailureAndCancellation(t *testing.T) {
	f := newOfflineVerificationTestFixture(t, profile.ModeCapacity)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.failureStage = "guest"
	f.failure = errors.New("guest final evidence unavailable")

	f.onStage = func(stage string) {
		if stage == "guest" {
			cancel()
		}
	}

	err := f.run(t, ctx)

	if !errors.Is(err, f.failure) ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, errOfflineVerification) {
		t.Fatalf("combined final-stage failure lost: %v", err)
	}
}

func TestOfflineVerificationBoundaryNativeDependencies(t *testing.T) {
	operations := newOfflineVerificationOperations()

	if !operations.valid() {
		t.Fatal("incomplete native verification binding")
	}

	directory := t.TempDir()

	if err := operations.verifyArtifacts(
		directory,
		strings.Repeat("a", 40),
	); err == nil {
		t.Fatal("missing artifact manifest accepted")
	}

	if _, err := operations.verifyHost(
		directory,
		profile.ModeStandard,
	); err == nil {
		t.Fatal("missing host evidence accepted")
	}

	if _, err := operations.verifyTAP(
		filepath.Join(directory, "host-regression.tap"),
		tapHostRegression,
	); err == nil {
		t.Fatal("missing regression TAP evidence accepted")
	}

	if _, err := operations.verifyGuest(
		directory,
		profile.ModeCapacity,
	); err == nil {
		t.Fatal("missing guest evidence accepted")
	}
}

func TestOfflineVerificationBoundaryNativeMissingContext(t *testing.T) {
	f := newOfflineVerificationTestFixture(t, profile.ModeStandard)

	var missing context.Context

	err := Run(missing, f.mode, f.settings)

	if !errors.Is(err, errInvalidOfflineVerification) {
		t.Fatalf("missing native context accepted: %v", err)
	}
}
