package networkprobe

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

type heldTCPFlowPoll func(
	context.Context,
	net.Conn,
	time.Duration,
) (bool, error)

type heldUDPFlowObservation func(
	context.Context,
	net.Conn,
	uint8,
) (receipt.Counters, bool, error)

// PollTCP observes remote TCP termination without releasing
// the connection or changing the successful DNS counters.
func (flow *heldNetworkFlow) PollTCP(
	ctx context.Context,
	window time.Duration,
) (bool, error) {
	return flow.pollTCPWith(ctx, window, pollHeldTCP)
}

func (flow *heldNetworkFlow) pollTCPWith(
	ctx context.Context,
	window time.Duration,
	poll heldTCPFlowPoll,
) (bool, error) {
	if ctx == nil ||
		flow == nil ||
		flow.closed ||
		flow.tcp == nil ||
		flow.udp == nil ||
		poll == nil ||
		window <= 0 ||
		window > heldTCPPollWindow {
		return false, errInvalidProbeSocket
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return false, err
	}

	closed, err := poll(
		ctx,
		flow.tcp,
		window,
	)

	if err = errors.Join(err, tcpProbeStatus(ctx)); err != nil {
		return false, err
	}

	return closed, nil
}

// ObserveUDP observes the held UDP socket.
//
// Only successfully validated DNS exchanges advance the
// accumulated counters. Observed unavailability preserves
// the existing counters and does not release the socket.
func (flow *heldNetworkFlow) ObserveUDP(
	ctx context.Context,
) (bool, error) {
	return flow.observeUDPWith(ctx, observeHeldUDPDNS)
}

func (flow *heldNetworkFlow) observeUDPWith(
	ctx context.Context,
	observe heldUDPFlowObservation,
) (bool, error) {
	if ctx == nil ||
		flow == nil ||
		flow.closed ||
		flow.tcp == nil ||
		flow.udp == nil ||
		observe == nil {
		return false, errInvalidProbeSocket
	}

	if !validDNSCounters(flow.counters) {
		return false, errInvalidDNSCounters
	}

	if flow.rcode > 15 {
		return false, errInvalidDNSProbe
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return false, err
	}

	exchange, unavailable, err := observe(
		ctx,
		flow.udp,
		flow.rcode,
	)

	if err = errors.Join(err, tcpProbeStatus(ctx)); err != nil {
		return false, err
	}

	if unavailable {
		if exchange != (receipt.Counters{}) {
			return false, errInvalidDNSCounters
		}

		return true, nil
	}

	counters, err := accumulateDNSExchange(
		flow.counters,
		exchange,
	)
	if err != nil {
		return false, err
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return false, err
	}

	flow.counters = counters

	return false, nil
}
