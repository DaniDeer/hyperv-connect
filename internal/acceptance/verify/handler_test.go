package verify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var offlineVerificationTestSequence = []string{
	"artifacts",
	"host",
	"regression",
	"acceptance",
	"guest",
}

type offlineVerificationTestFixture struct {
	settings profile.VerifyProfile
	mode     profile.Mode
	host     offlineHostObservation
	guest    guestEvidenceObservation

	calls        []string
	failureStage string
	failure      error
	onStage      func(string)
}

func newOfflineVerificationTestFixture(
	t *testing.T,
	mode profile.Mode,
) *offlineVerificationTestFixture {
	t.Helper()

	digest := sha256.Sum256([]byte("qualified console evidence"))

	completion := receipt.Receipt{
		Kind:          receipt.GuestAccepted,
		RunID:         strings.Repeat("a", 32),
		ConsoleSHA256: hex.EncodeToString(digest[:]),
		Counters: receipt.Counters{
			SentDatagrams:     3,
			ReceivedDatagrams: 3,
			SentBytes:         87,
			ReceivedBytes:     360,
		},
	}

	return &offlineVerificationTestFixture{
		mode: mode,
		settings: profile.VerifyProfile{
			ArtifactDirectory:      t.TempDir(),
			HostEvidenceDirectory:  t.TempDir(),
			GuestEvidenceDirectory: t.TempDir(),
			ExpectedRevision:       strings.Repeat("b", 40),
		},
		host: offlineHostObservation{
			consoleDigest: digest,
			completion:    completion,
		},
		guest: guestEvidenceObservation{
			completion: completion,
		},
	}
}

func (f *offlineVerificationTestFixture) stage(name string) error {
	f.calls = append(f.calls, name)

	if f.onStage != nil {
		f.onStage(name)
	}

	if name == f.failureStage {
		return f.failure
	}

	return nil
}

func (f *offlineVerificationTestFixture) operations(
	t *testing.T,
) offlineVerificationOperations {
	t.Helper()

	return offlineVerificationOperations{
		verifyArtifacts: func(directory, revision string) error {
			if directory != f.settings.ArtifactDirectory ||
				revision != f.settings.ExpectedRevision {
				t.Fatal("artifact settings changed")
			}

			return f.stage("artifacts")
		},
		verifyHost: func(
			directory string,
			mode profile.Mode,
		) (offlineHostObservation, error) {
			if directory != f.settings.HostEvidenceDirectory ||
				mode != f.mode {
				t.Fatal("host settings changed")
			}

			return f.host, f.stage("host")
		},
		verifyTAP: func(
			path string,
			kind acceptanceTAPKind,
		) (time.Duration, error) {
			switch kind {
			case tapHostRegression:
				if path != filepath.Join(
					f.settings.HostEvidenceDirectory,
					"host-regression.tap",
				) {
					t.Fatal("incorrect regression TAP path")
				}

				return 0, f.stage("regression")

			case tapHostAcceptance:
				if path != filepath.Join(
					f.settings.HostEvidenceDirectory,
					"host-acceptance.tap",
				) {
					t.Fatal("incorrect acceptance TAP path")
				}

				return 0, f.stage("acceptance")

			default:
				t.Fatal("unexpected TAP contract")
				return 0, errInvalidOfflineVerification
			}
		},
		verifyGuest: func(
			directory string,
			mode profile.Mode,
		) (guestEvidenceObservation, error) {
			if directory != f.settings.GuestEvidenceDirectory ||
				mode != f.mode {
				t.Fatal("guest settings changed")
			}

			return f.guest, f.stage("guest")
		},
	}
}

func (f *offlineVerificationTestFixture) run(
	t *testing.T,
	ctx context.Context,
) error {
	t.Helper()

	return runOfflineVerificationWith(
		ctx,
		f.mode,
		f.settings,
		f.operations(t),
	)
}

func TestOfflineVerificationSequence(t *testing.T) {
	for _, mode := range []profile.Mode{
		profile.ModeStandard,
		profile.ModeCapacity,
	} {
		t.Run(string(mode), func(t *testing.T) {
			f := newOfflineVerificationTestFixture(t, mode)

			if err := f.run(t, t.Context()); err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(f.calls, offlineVerificationTestSequence) {
				t.Fatalf("incorrect verification sequence: %v", f.calls)
			}
		})
	}
}

func TestOfflineVerificationStageFailures(t *testing.T) {
	for index, stage := range offlineVerificationTestSequence {
		t.Run(stage, func(t *testing.T) {
			f := newOfflineVerificationTestFixture(
				t,
				profile.ModeStandard,
			)

			f.failureStage = stage
			f.failure = errors.New("independent evidence failure")

			err := f.run(t, t.Context())

			if !errors.Is(err, errOfflineVerification) ||
				!errors.Is(err, f.failure) {
				t.Fatalf("verification failure lost: %v", err)
			}

			if !slices.Equal(
				f.calls,
				offlineVerificationTestSequence[:index+1],
			) {
				t.Fatalf("verification continued after failure: %v", f.calls)
			}
		})
	}
}

func TestOfflineVerificationCancellation(t *testing.T) {
	t.Run("before-start", func(t *testing.T) {
		f := newOfflineVerificationTestFixture(t, profile.ModeStandard)

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		if err := f.run(t, ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation lost: %v", err)
		}

		if len(f.calls) != 0 {
			t.Fatalf("cancelled verification executed: %v", f.calls)
		}
	})

	for index, stage := range offlineVerificationTestSequence {
		t.Run(stage, func(t *testing.T) {
			f := newOfflineVerificationTestFixture(t, profile.ModeCapacity)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			f.onStage = func(current string) {
				if current == stage {
					cancel()
				}
			}

			err := f.run(t, ctx)

			if !errors.Is(err, context.Canceled) {
				t.Fatalf("cancellation lost: %v", err)
			}

			if !slices.Equal(
				f.calls,
				offlineVerificationTestSequence[:index+1],
			) {
				t.Fatalf("verification continued after cancellation: %v", f.calls)
			}
		})
	}
}

func TestOfflineVerificationCombinedFailure(t *testing.T) {
	f := newOfflineVerificationTestFixture(t, profile.ModeStandard)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.failureStage = "host"
	f.failure = errors.New("host evidence acquisition failed")

	f.onStage = func(stage string) {
		if stage == "host" {
			cancel()
		}
	}

	err := f.run(t, ctx)

	if !errors.Is(err, f.failure) ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, errOfflineVerification) {
		t.Fatalf("combined failure lost: %v", err)
	}

	if !slices.Equal(f.calls, []string{"artifacts", "host"}) {
		t.Fatalf("verification continued after combined failure: %v", f.calls)
	}
}

func TestOfflineVerificationReceiptMismatch(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*receipt.Receipt)
	}{
		{
			"foreign-run",
			func(value *receipt.Receipt) {
				value.RunID = strings.Repeat("c", 32)
			},
		},
		{
			"different-sent-bytes",
			func(value *receipt.Receipt) {
				value.Counters.SentBytes++
			},
		},
		{
			"different-received-bytes",
			func(value *receipt.Receipt) {
				value.Counters.ReceivedBytes++
			},
		},
		{
			"different-datagrams",
			func(value *receipt.Receipt) {
				value.Counters.SentDatagrams++
				value.Counters.ReceivedDatagrams++
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			f := newOfflineVerificationTestFixture(t, profile.ModeStandard)

			test.mutate(&f.guest.completion)

			err := f.run(t, t.Context())

			if !errors.Is(err, receipt.ErrReceiptMismatch) {
				t.Fatalf("uncorrelated completion accepted: %v", err)
			}

			if !slices.Equal(f.calls, offlineVerificationTestSequence) {
				t.Fatalf("incomplete verification sequence: %v", f.calls)
			}
		})
	}
}

func TestOfflineVerificationDigestMismatch(t *testing.T) {
	f := newOfflineVerificationTestFixture(t, profile.ModeStandard)

	// Both receipts agree but refer to different console evidence.
	foreign := strings.Repeat("d", 64)

	f.host.completion.ConsoleSHA256 = foreign
	f.guest.completion.ConsoleSHA256 = foreign

	err := f.run(t, t.Context())

	if !errors.Is(err, receipt.ErrReceiptMismatch) {
		t.Fatalf("uncorrelated console evidence accepted: %v", err)
	}
}

func TestOfflineVerificationInvalidContract(t *testing.T) {
	f := newOfflineVerificationTestFixture(t, profile.ModeStandard)

	valid := f.operations(t)

	tests := []offlineVerificationOperations{
		{},
		{
			verifyHost:  valid.verifyHost,
			verifyTAP:   valid.verifyTAP,
			verifyGuest: valid.verifyGuest,
		},
		{
			verifyArtifacts: valid.verifyArtifacts,
			verifyTAP:       valid.verifyTAP,
			verifyGuest:     valid.verifyGuest,
		},
		{
			verifyArtifacts: valid.verifyArtifacts,
			verifyHost:      valid.verifyHost,
			verifyGuest:     valid.verifyGuest,
		},
		{
			verifyArtifacts: valid.verifyArtifacts,
			verifyHost:      valid.verifyHost,
			verifyTAP:       valid.verifyTAP,
		},
	}

	for _, operations := range tests {
		err := runOfflineVerificationWith(
			t.Context(),
			f.mode,
			f.settings,
			operations,
		)

		if !errors.Is(err, errInvalidOfflineVerification) {
			t.Fatalf("invalid operations accepted: %v", err)
		}
	}

	var missing context.Context

	err := runOfflineVerificationWith(
		missing,
		f.mode,
		f.settings,
		valid,
	)

	if !errors.Is(err, errInvalidOfflineVerification) {
		t.Fatalf("missing context accepted: %v", err)
	}

	err = runOfflineVerificationWith(
		t.Context(),
		profile.Mode("unsupported"),
		f.settings,
		valid,
	)

	if !errors.Is(err, errInvalidOfflineVerification) {
		t.Fatalf("invalid mode accepted: %v", err)
	}

	if len(f.calls) != 0 {
		t.Fatalf("invalid verification executed: %v", f.calls)
	}
}

func TestOfflineVerificationNativeCancelled(t *testing.T) {
	f := newOfflineVerificationTestFixture(t, profile.ModeStandard)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := Run(ctx, f.mode, f.settings)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("native cancellation lost: %v", err)
	}
}

func TestOfflineVerificationNativeMissingArtifacts(t *testing.T) {
	f := newOfflineVerificationTestFixture(t, profile.ModeStandard)

	f.settings.ArtifactDirectory = filepath.Join(
		f.settings.ArtifactDirectory,
		"unavailable",
	)

	err := Run(t.Context(), f.mode, f.settings)

	if !errors.Is(err, errOfflineVerification) ||
		!strings.Contains(err.Error(), "artifact directory unavailable") {
		t.Fatalf("native artifact acquisition failure lost: %v", err)
	}
}
