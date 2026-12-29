package host

import (
	"context"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

// prepareShutdown qualifies the inactive baseline, authorizes guest
// preparation, accepts guest readiness, and observes active flows.
func (c *hostShutdownCoordinator) prepareShutdown(
	ctx context.Context,
) (hostShutdownActive, error) {
	if err := c.liveStatus(ctx); err != nil {
		return hostShutdownActive{}, err
	}

	baseline, err := c.operations.waitForBaseline(ctx)
	if err != nil {
		return hostShutdownActive{}, err
	}

	if err := c.liveStatus(ctx); err != nil {
		return hostShutdownActive{}, err
	}

	if !baseline.valid() {
		return hostShutdownActive{}, errInvalidShutdownEvidence
	}

	if err := c.state.BaselineVerified(); err != nil {
		return hostShutdownActive{}, err
	}

	return c.authorizeAndObserveActive(ctx, baseline)
}

func (c *hostShutdownCoordinator) authorizeAndObserveActive(
	ctx context.Context,
	baseline hostShutdownBaseline,
) (hostShutdownActive, error) {
	done := c.operations.termination.operations.done

	authorization := receipt.Receipt{
		Kind:  receipt.ShutdownAuthorized,
		RunID: c.runID,
	}

	if err := c.publishReceipt(ctx, done, authorization); err != nil {
		return hostShutdownActive{}, err
	}

	if err := c.liveStatus(ctx); err != nil {
		return hostShutdownActive{}, err
	}

	if err := c.state.AuthorizationPublished(authorization); err != nil {
		return hostShutdownActive{}, err
	}

	ready, err := c.readReceipt(ctx, done)
	if err != nil {
		return hostShutdownActive{}, err
	}

	if err := c.liveStatus(ctx); err != nil {
		return hostShutdownActive{}, err
	}

	if err := c.state.AcceptGuestReady(ready); err != nil {
		return hostShutdownActive{}, err
	}

	acceptedAfter := c.operations.now()

	if acceptedAfter.IsZero() {
		return hostShutdownActive{}, errInvalidShutdownEvidence
	}

	if err := c.liveStatus(ctx); err != nil {
		return hostShutdownActive{}, err
	}

	active, err := c.operations.waitForActive(
		ctx,
		baseline,
		acceptedAfter,
	)
	if err != nil {
		return hostShutdownActive{}, err
	}

	if err := c.liveStatus(ctx); err != nil {
		return hostShutdownActive{}, err
	}

	// Preserve the previously qualified baseline and readiness
	// boundary across the independently evaluated observation.
	if !active.baseline.matches(baseline) ||
		!active.acceptedAfter.Equal(acceptedAfter) ||
		!active.timestamp.After(baseline.timestamp) ||
		!active.timestamp.After(acceptedAfter) {
		return hostShutdownActive{}, errInvalidShutdownEvidence
	}

	if err := c.state.ActiveEvidenceVerified(); err != nil {
		return hostShutdownActive{}, err
	}

	c.offline.ready = ready

	return active, nil
}
