package host

import (
	"context"
	"errors"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/artifact"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var errHostAcceptanceUnavailable = errors.New(
	"host acceptance: orchestration unavailable",
)

// hostAcceptanceOperations binds the qualified host acceptance
// components without duplicating their validation responsibilities.
//
// A successful process acquisition must return an owned process.
// Runtime invocation immediately receives its cleanup responsibility,
// including when the acceptance context has already been cancelled.
type hostAcceptanceOperations struct {
	preflight                  func(profile.HostProfile) (hostPreflight, error)
	verifyArtifacts            func(string, string) (artifact.VerifiedHostArtifacts, error)
	newRunID                   func() (string, error)
	validateReportDestinations func(evidenceDestinations, bool) error
	runRegressions             func(context.Context, artifact.VerifiedHostArtifacts) (hostRegressionResult, error)
	publishRegressionReport    func(string, hostReportQualification) error
	startConnector             func(hostPreflight, artifact.VerifiedHostArtifacts) (*hostProcess, error)
	runRuntime                 func(context.Context, profile.Mode, string, *hostProcess, evidenceDestinations) error
	publishAcceptanceReport    func(string, hostReportQualification) error
}

func (o hostAcceptanceOperations) valid() bool {
	return o.preflight != nil &&
		o.verifyArtifacts != nil &&
		o.newRunID != nil &&
		o.validateReportDestinations != nil &&
		o.runRegressions != nil &&
		o.publishRegressionReport != nil &&
		o.startConnector != nil &&
		o.runRuntime != nil &&
		o.publishAcceptanceReport != nil
}

// runHostAcceptanceWith executes the complete host acceptance
// sequence using independently qualified components.
//
// Regression evidence is published before connector acquisition.
// Final acceptance evidence requires successful runtime and shutdown
// completion, including guest receipt correlation.
func runHostAcceptanceWith(
	ctx context.Context,
	mode profile.Mode,
	settings profile.HostProfile,
	operations hostAcceptanceOperations,
) error {
	if ctx == nil ||
		!operations.valid() ||
		(mode != profile.ModeStandard && mode != profile.ModeCapacity) {
		return errHostAcceptanceUnavailable
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	var qualification hostReportQualification

	preflight, err := operations.preflight(settings)
	if err := errors.Join(err, ctx.Err()); err != nil {
		return err
	}

	qualification.preflightVerified = true

	verified, err := operations.verifyArtifacts(
		settings.ArtifactDirectory,
		settings.ExpectedRevision,
	)
	if err := errors.Join(err, ctx.Err()); err != nil {
		return err
	}

	qualification.artifactsVerified = true

	runID, err := operations.newRunID()
	if err := errors.Join(err, ctx.Err()); err != nil {
		return err
	}

	if _, err := receipt.Encode(receipt.Receipt{
		Kind:  receipt.ShutdownAuthorized,
		RunID: runID,
	}); err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	err = operations.validateReportDestinations(
		preflight.evidence,
		true,
	)
	if err := errors.Join(err, ctx.Err()); err != nil {
		return err
	}

	regressions, err := operations.runRegressions(ctx, verified)
	if err := errors.Join(err, ctx.Err()); err != nil {
		return err
	}

	if !regressions.valid() {
		return errHostReportIncomplete
	}

	qualification.regressions = regressions

	err = operations.publishRegressionReport(
		settings.ArtifactDirectory,
		qualification,
	)
	if err := errors.Join(err, ctx.Err()); err != nil {
		return err
	}

	qualification.regressionReportPublished = true

	owned, err := operations.startConnector(preflight, verified)
	if err != nil {
		return errors.Join(err, ctx.Err())
	}

	if owned == nil {
		return errors.Join(errHostLaunchUnavailable, ctx.Err())
	}

	// Do not return on cancellation after successful acquisition.
	// Runtime orchestration must receive process ownership so it can
	// independently terminate and observe the acquired process.
	err = operations.runRuntime(
		ctx,
		mode,
		runID,
		owned,
		preflight.evidence,
	)
	if err := errors.Join(err, ctx.Err()); err != nil {
		return err
	}

	qualification.shutdownCompleted = true

	if !qualification.acceptanceReady() {
		return errHostReportIncomplete
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	// Successful final publication is the acceptance commit point.
	// Previously published regression evidence is never removed.
	return operations.publishAcceptanceReport(
		settings.ArtifactDirectory,
		qualification,
	)
}
