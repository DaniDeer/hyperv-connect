package networkprobe

import (
	"context"
	"errors"
	"net/netip"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var errHeldFlowAPIUnavailable = errors.New(
	"held flow operation unavailable",
)

// HeldFlow owns an admitted TCP connection and UDP flow.
//
// Operations require exclusive ownership and must not run
// concurrently. A lifecycle operation may be started only
// once. Its caller must await completion before inspecting
// counters or releasing sockets.
//
// A HeldFlow must not be copied after acquisition.
type HeldFlow struct {
	flow             *heldNetworkFlow
	lifecycleStarted bool
}

type heldFlowAPIAcquire func(
	context.Context,
	netip.Addr,
	netip.AddrPort,
	netip.AddrPort,
	uint8,
) (*heldNetworkFlow, error)

type heldFlowAPILifecycle func(
	context.Context,
	*heldNetworkFlow,
	heldFlowLifecycleMode,
	<-chan struct{},
) (heldFlowTransportObservation, error)

// OpenHeldFlow admits the first authorized TCP endpoint and
// the authorized UDP endpoint, including initial DNS validation.
func OpenHeldFlow(
	ctx context.Context,
	settings ExternalProbeSettings,
) (*HeldFlow, error) {
	return openHeldFlowWith(
		ctx,
		settings,
		openHeldNetworkFlow,
	)
}

func openHeldFlowWith(
	ctx context.Context,
	settings ExternalProbeSettings,
	acquire heldFlowAPIAcquire,
) (*HeldFlow, error) {
	if ctx == nil ||
		!settings.valid() ||
		acquire == nil {
		return nil, errHeldFlowAPIUnavailable
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return nil, err
	}

	owned, err := acquire(
		ctx,
		settings.Source,
		settings.TCPAllowed[0],
		settings.UDPAllowed,
		settings.DNSRCode,
	)

	err = errors.Join(err, tcpProbeStatus(ctx))

	if err == nil {
		switch {
		case owned == nil ||
			owned.closed ||
			owned.tcp == nil ||
			owned.udp == nil ||
			owned.rcode != settings.DNSRCode ||
			owned.exchange == nil:
			err = errHeldFlowAPIUnavailable

		case !validSingleDNSExchange(owned.Counters()):
			err = errInvalidDNSCounters
		}
	}

	if err != nil {
		if owned != nil {
			err = errors.Join(err, owned.Close())
		}

		return nil, err
	}

	return &HeldFlow{
		flow: owned,
	}, nil
}

// Counters returns the accumulated successful DNS exchanges.
func (flow *HeldFlow) Counters() receipt.Counters {
	if flow == nil || flow.flow == nil {
		return receipt.Counters{}
	}

	return flow.flow.Counters()
}

// HoldForRecovery awaits an explicitly coordinated release.
//
// The coordinator closes release only after independently
// establishing the required recovery transport interruption.
func (flow *HeldFlow) HoldForRecovery(
	ctx context.Context,
	release <-chan struct{},
) error {
	return flow.runLifecycleWith(
		ctx,
		heldFlowRecovery,
		release,
		runHeldFlowLifecycle,
	)
}

// ObserveShutdown requires observed TCP termination and UDP
// unavailability. Host receipt correlation remains separate.
func (flow *HeldFlow) ObserveShutdown(
	ctx context.Context,
) error {
	return flow.runLifecycleWith(
		ctx,
		heldFlowShutdown,
		nil,
		runHeldFlowLifecycle,
	)
}

func (flow *HeldFlow) runLifecycleWith(
	ctx context.Context,
	mode heldFlowLifecycleMode,
	release <-chan struct{},
	lifecycle heldFlowAPILifecycle,
) error {
	if ctx == nil ||
		flow == nil ||
		flow.flow == nil ||
		flow.flow.closed ||
		flow.flow.tcp == nil ||
		flow.flow.udp == nil ||
		flow.lifecycleStarted ||
		!validSingleDNSExchange(flow.Counters()) ||
		lifecycle == nil ||
		(mode != heldFlowRecovery &&
			mode != heldFlowShutdown) ||
		(mode == heldFlowRecovery && release == nil) ||
		(mode == heldFlowShutdown && release != nil) {
		return errHeldFlowAPIUnavailable
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return err
	}

	// Once started, this lifecycle cannot be retried,
	// including after failure or cancellation.
	flow.lifecycleStarted = true

	observed, err := lifecycle(
		ctx,
		flow.flow,
		mode,
		release,
	)

	if err = errors.Join(err, tcpProbeStatus(ctx)); err != nil {
		return err
	}

	switch mode {
	case heldFlowRecovery:
		if !heldFlowLifecycleReleased(release) {
			return errHeldFlowAPIUnavailable
		}

	case heldFlowShutdown:
		if !observed.tcpClosed ||
			!observed.udpUnavailable {
			return errHeldFlowAPIUnavailable
		}
	}

	return nil
}

// Close releases both owned sockets. Repeated calls preserve
// the original release result.
func (flow *HeldFlow) Close() error {
	if flow == nil || flow.flow == nil {
		return errHeldFlowAPIUnavailable
	}

	return flow.flow.Close()
}
