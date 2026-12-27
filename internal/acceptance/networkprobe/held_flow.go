package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

// heldNetworkFlow owns two sockets and their correlated UDP
// counters. Its methods must be used by one coordinating owner.
type heldNetworkFlow struct {
	tcp      net.Conn
	udp      net.Conn
	rcode    uint8
	counters receipt.Counters
	exchange udpDNSFlowExchange
	closed   bool
	closeErr error
}

func openHeldNetworkFlow(
	ctx context.Context,
	source netip.Addr,
	tcpTarget netip.AddrPort,
	udpTarget netip.AddrPort,
	rcode uint8,
) (*heldNetworkFlow, error) {
	return openHeldNetworkFlowWith(
		ctx,
		source,
		tcpTarget,
		udpTarget,
		rcode,
		acquireLocalTCPService,
		acquireLocalUDPService,
		exchangeUDPDNS,
	)
}

// openHeldNetworkFlowWith transfers ownership only after both
// acquisitions and the initial DNS exchange have succeeded.
func openHeldNetworkFlowWith(
	ctx context.Context,
	source netip.Addr,
	tcpTarget netip.AddrPort,
	udpTarget netip.AddrPort,
	rcode uint8,
	acquireTCP localServiceAcquire,
	acquireUDP localServiceAcquire,
	exchange udpDNSFlowExchange,
) (result *heldNetworkFlow, resultErr error) {
	if ctx == nil ||
		acquireTCP == nil ||
		acquireUDP == nil ||
		exchange == nil ||
		!validProbeEndpoint("tcp4", source, tcpTarget) ||
		!validProbeEndpoint("udp4", source, udpTarget) {
		return nil, errInvalidProbeSocket
	}

	if rcode > 15 {
		return nil, errInvalidDNSProbe
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	flow := &heldNetworkFlow{
		rcode:    rcode,
		exchange: exchange,
	}

	defer func() {
		resultErr = errors.Join(resultErr, ctx.Err())

		if resultErr != nil {
			resultErr = errors.Join(resultErr, flow.Close())
			result = nil
		}
	}()

	var err error

	flow.tcp, err = acquireTCP(ctx, source, tcpTarget)
	if err != nil {
		return nil, err
	}

	if flow.tcp == nil {
		return nil, errInvalidProbeSocket
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	flow.udp, err = acquireUDP(ctx, source, udpTarget)

	if sameLocalCapacitySocket(flow.tcp, flow.udp) {
		flow.udp = nil
		return nil, errors.Join(errInvalidProbeSocket, err)
	}

	if err != nil {
		return nil, err
	}

	if flow.udp == nil {
		return nil, errInvalidProbeSocket
	}

	if err := flow.Keepalive(ctx); err != nil {
		return nil, err
	}

	return flow, nil
}

// Counters returns a value snapshot of completed DNS exchanges.
// Completed counters remain available after socket cleanup.
func (flow *heldNetworkFlow) Counters() receipt.Counters {
	if flow == nil {
		return receipt.Counters{}
	}

	return flow.counters
}

// Keepalive performs one independently validated DNS exchange.
// A failed or overflowing exchange leaves previous counters intact.
func (flow *heldNetworkFlow) Keepalive(ctx context.Context) error {
	if ctx == nil ||
		flow == nil ||
		flow.closed ||
		flow.tcp == nil ||
		flow.udp == nil ||
		flow.exchange == nil {
		return errInvalidProbeSocket
	}

	counters, err := appendUDPFlowExchange(
		ctx,
		flow.udp,
		flow.rcode,
		flow.exchange,
		flow.counters,
	)
	if err != nil {
		return err
	}

	flow.counters = counters

	return nil
}

// Close releases both sockets exactly once and preserves every
// cleanup error for subsequent calls.
func (flow *heldNetworkFlow) Close() error {
	if flow == nil {
		return errInvalidProbeSocket
	}

	if flow.closed {
		return flow.closeErr
	}

	flow.closed = true

	tcp := flow.tcp
	udp := flow.udp

	flow.tcp = nil
	flow.udp = nil

	if tcp != nil {
		flow.closeErr = errors.Join(flow.closeErr, tcp.Close())
	}

	if udp != nil {
		flow.closeErr = errors.Join(flow.closeErr, udp.Close())
	}

	return flow.closeErr
}
