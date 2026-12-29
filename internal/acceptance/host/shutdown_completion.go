package host

import (
	"context"
	"encoding/hex"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/hostevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

// terminateHost qualifies cooperative interruption and actual successful
// process exit without permitting forced termination on the success path.
func (c *hostShutdownCoordinator) terminateHost(
	ctx context.Context,
) (process.ExitResult, error) {
	if err := c.operations.termination.request(ctx); err != nil {
		return process.ExitResult{}, err
	}

	if err := ctx.Err(); err != nil {
		return process.ExitResult{}, err
	}

	if err := c.state.ShutdownRequested(); err != nil {
		return process.ExitResult{}, err
	}

	exit, err := c.operations.termination.waitForExit(ctx)
	if err != nil {
		return process.ExitResult{}, err
	}

	if err := ctx.Err(); err != nil {
		return process.ExitResult{}, err
	}

	if err := c.state.ExitObserved(); err != nil {
		return process.ExitResult{}, err
	}

	return exit, nil
}

// shutdownExpectation preserves the live shutdown observation boundary
// for independent final evidence qualification.
func shutdownExpectation(
	active hostShutdownActive,
) hostevidence.ShutdownExpectation {
	return hostevidence.ShutdownExpectation{
		InstanceID:          active.baseline.instanceID,
		VMID:                active.baseline.vmID,
		RuntimeID:           active.baseline.runtimeID,
		BaselineTime:        active.baseline.timestamp,
		ReadinessAcceptedAt: active.acceptedAfter,
		ActiveTime:          active.timestamp,
		TCPRequests:         active.baseline.tcpRequests,
		UDPRequests:         active.baseline.udpRequests,
	}
}

// verifyAndPublish retains one independently verified final evidence
// result for exit report publication and guest completion correlation.
func (c *hostShutdownCoordinator) verifyAndPublish(
	ctx context.Context,
	active hostShutdownActive,
	exit process.ExitResult,
) (hostShutdownVerified, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	expected := shutdownExpectation(active)

	verified, err := c.operations.verifyFinal(expected)
	if err != nil {
		return nil, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if verified == nil {
		return nil, errInvalidShutdownEvidence
	}

	digest := verified.ConsoleDigest()

	if err := c.state.FinalEvidenceVerified(digest); err != nil {
		return nil, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if err := c.operations.publishExit(exit, digest); err != nil {
		return nil, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if err := c.state.ExitEvidencePublished(); err != nil {
		return nil, err
	}

	stopped := receipt.Receipt{
		Kind:          receipt.HostStopped,
		RunID:         c.runID,
		ConsoleSHA256: hex.EncodeToString(digest[:]),
	}

	if err := c.publishReceipt(ctx, nil, stopped); err != nil {
		return nil, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if err := c.state.CompletionPublished(stopped); err != nil {
		return nil, err
	}

	c.offline.expected = expected
	c.offline.stopped = stopped

	return verified, nil
}

// completeShutdown independently correlates the guest completion
// receipt and the retained verified shutdown probe counters.
func (c *hostShutdownCoordinator) completeShutdown(
	ctx context.Context,
	verified hostShutdownVerified,
) error {
	guest, err := c.readReceipt(ctx, nil)
	if err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if err := c.state.AcceptGuestCompletion(guest); err != nil {
		return err
	}

	if err := verified.CorrelateGuestCounters(guest.Counters); err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if err := c.state.Complete(); err != nil {
		return err
	}

	c.offline.accepted = guest

	return nil
}
