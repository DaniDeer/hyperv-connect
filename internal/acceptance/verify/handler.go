package verify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/artifact"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/host"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var (
	errInvalidOfflineVerification = errors.New(
		"invalid offline acceptance verification",
	)
	errOfflineVerification = errors.New(
		"offline acceptance verification failed",
	)
)

type offlineHostObservation struct {
	consoleDigest [sha256.Size]byte
	completion    receipt.Receipt
}

type offlineVerificationOperations struct {
	verifyArtifacts func(string, string) error
	verifyHost      func(string, profile.Mode) (offlineHostObservation, error)
	verifyTAP       func(string, acceptanceTAPKind) (time.Duration, error)
	verifyGuest     func(string, profile.Mode) (guestEvidenceObservation, error)
}

func (operations offlineVerificationOperations) valid() bool {
	return operations.verifyArtifacts != nil &&
		operations.verifyHost != nil &&
		operations.verifyTAP != nil &&
		operations.verifyGuest != nil
}

func validOfflineVerificationSettings(
	settings profile.VerifyProfile,
) bool {
	for _, directory := range [...]string{
		settings.ArtifactDirectory,
		settings.HostEvidenceDirectory,
		settings.GuestEvidenceDirectory,
	} {
		if !filepath.IsAbs(directory) ||
			filepath.Clean(directory) != directory ||
			strings.IndexFunc(directory, unicode.IsControl) != -1 {
			return false
		}
	}

	if len(settings.ExpectedRevision) != 40 {
		return false
	}

	_, err := hex.DecodeString(settings.ExpectedRevision)

	return err == nil
}

func offlineVerificationContextError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if deadline, ok := ctx.Deadline(); ok &&
		!time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}

	return nil
}

func offlineVerificationStatus(
	ctx context.Context,
	stage string,
	cause error,
) error {
	failure := errors.Join(
		cause,
		offlineVerificationContextError(ctx),
	)

	if failure == nil {
		return nil
	}

	return errors.Join(
		errOfflineVerification,
		fmt.Errorf("%s: %w", stage, failure),
	)
}

func verifyOfflineArtifacts(directory, revision string) error {
	_, err := artifact.VerifyHostArtifacts(directory, revision)

	return err
}

func observeOfflineHostEvidence(
	directory string,
	mode profile.Mode,
) (offlineHostObservation, error) {
	verified, err := host.VerifyOfflineEvidence(directory, mode)
	if err != nil {
		return offlineHostObservation{}, err
	}

	return offlineHostObservation{
		consoleDigest: verified.HostEvidence().ConsoleDigest(),
		completion:    verified.Completion(),
	}, nil
}

func newOfflineVerificationOperations() offlineVerificationOperations {
	return offlineVerificationOperations{
		verifyArtifacts: verifyOfflineArtifacts,
		verifyHost:      observeOfflineHostEvidence,
		verifyTAP:       verifyTAPEvidence,
		verifyGuest:     verifyGuestEvidence,
	}
}

func verifyOfflineHostTAPReports(
	ctx context.Context,
	directory string,
	verifyTAP func(string, acceptanceTAPKind) (time.Duration, error),
) error {
	reports := [...]struct {
		filename string
		kind     acceptanceTAPKind
	}{
		{
			filename: "host-regression.tap",
			kind:     tapHostRegression,
		},
		{
			filename: "host-acceptance.tap",
			kind:     tapHostAcceptance,
		},
	}

	for _, report := range reports {
		if err := offlineVerificationStatus(
			ctx,
			report.filename,
			nil,
		); err != nil {
			return err
		}

		_, err := verifyTAP(
			filepath.Join(directory, report.filename),
			report.kind,
		)

		if err := offlineVerificationStatus(
			ctx,
			report.filename,
			err,
		); err != nil {
			return err
		}
	}

	return nil
}

func correlateOfflineVerification(
	hostObservation offlineHostObservation,
	guestObservation guestEvidenceObservation,
) error {
	if hostObservation.completion != guestObservation.completion {
		return receipt.ErrReceiptMismatch
	}

	if err := correlateGuestShutdownConsole(
		guestObservation.completion,
		hostObservation.consoleDigest,
	); err != nil {
		return errors.Join(receipt.ErrReceiptMismatch, err)
	}

	return nil
}

// Run verifies completed acceptance evidence without executing
// live acceptance operations or modifying evidence.
func Run(
	ctx context.Context,
	mode profile.Mode,
	settings profile.VerifyProfile,
) error {
	return runOfflineVerificationWith(
		ctx,
		mode,
		settings,
		newOfflineVerificationOperations(),
	)
}

func runOfflineVerificationWith(
	ctx context.Context,
	mode profile.Mode,
	settings profile.VerifyProfile,
	operations offlineVerificationOperations,
) error {
	if ctx == nil || !operations.valid() ||
		(mode != profile.ModeStandard && mode != profile.ModeCapacity) ||
		!validOfflineVerificationSettings(settings) {
		return errInvalidOfflineVerification
	}

	if err := offlineVerificationStatus(
		ctx,
		"artifacts",
		nil,
	); err != nil {
		return err
	}

	err := operations.verifyArtifacts(
		settings.ArtifactDirectory,
		settings.ExpectedRevision,
	)

	if err := offlineVerificationStatus(ctx, "artifacts", err); err != nil {
		return err
	}

	hostObservation, err := operations.verifyHost(
		settings.HostEvidenceDirectory,
		mode,
	)

	if err := offlineVerificationStatus(ctx, "host evidence", err); err != nil {
		return err
	}

	if err := verifyOfflineHostTAPReports(
		ctx,
		settings.HostEvidenceDirectory,
		operations.verifyTAP,
	); err != nil {
		return err
	}

	guestObservation, err := operations.verifyGuest(
		settings.GuestEvidenceDirectory,
		mode,
	)

	if err := offlineVerificationStatus(ctx, "guest evidence", err); err != nil {
		return err
	}

	return offlineVerificationStatus(
		ctx,
		"host and guest correlation",
		correlateOfflineVerification(
			hostObservation,
			guestObservation,
		),
	)
}
