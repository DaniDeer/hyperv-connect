package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

const (
	udpIdleTimeout            = 60 * time.Second
	udpIdleGrace              = 5 * time.Second
	udpInitialExchangeCount   = 3
	udpRecoveredExchangeCount = 1
	udpFlowDNSName            = "example.invalid"
)

type udpDNSFlowExchange func(
	context.Context,
	net.Conn,
	string,
	uint8,
	netip.Addr,
) (receipt.Counters, error)

type udpFlowWait func(context.Context, time.Duration) error

// waitProbeDelay waits without exceeding the caller's lifetime.
func waitProbeDelay(ctx context.Context, delay time.Duration) error {
	if ctx == nil || delay < 0 {
		return errInvalidProbeSocket
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if delay == 0 {
		return nil
	}

	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

// probeUDPFlow owns one UDP socket throughout the complete
// initial or recovered DNS flow.
func probeUDPFlow(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	rcode uint8,
	observeIdle bool,
) (receipt.Counters, error) {
	return probeUDPFlowWith(
		ctx,
		source,
		target,
		rcode,
		observeIdle,
		dialProbe,
		exchangeUDPDNS,
		waitProbeDelay,
	)
}

func probeUDPFlowWith(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	rcode uint8,
	observeIdle bool,
	dial udpProbeDial,
	exchange udpDNSFlowExchange,
	wait udpFlowWait,
) (result receipt.Counters, resultErr error) {
	if ctx == nil ||
		dial == nil ||
		exchange == nil ||
		wait == nil ||
		!validProbeEndpoint("udp4", source, target) {
		return receipt.Counters{}, errInvalidProbeSocket
	}

	if rcode > 15 {
		return receipt.Counters{}, errInvalidDNSProbe
	}

	if err := ctx.Err(); err != nil {
		return receipt.Counters{}, err
	}

	conn, err := acquireUDPSocket(ctx, source, target, dial)
	if err != nil {
		return receipt.Counters{}, err
	}

	defer func() {
		resultErr = errors.Join(resultErr, conn.Close(), ctx.Err())

		if resultErr != nil {
			result = receipt.Counters{}
		}
	}()

	exchangeCount := udpRecoveredExchangeCount

	if observeIdle {
		exchangeCount = udpInitialExchangeCount
	}

	for range exchangeCount {
		result, err = appendUDPFlowExchange(
			ctx, conn, rcode, exchange, result,
		)
		if err != nil {
			return receipt.Counters{}, err
		}
	}

	if observeIdle {
		if err := wait(ctx, udpIdleTimeout+udpIdleGrace); err != nil {
			return receipt.Counters{}, err
		}

		return appendUDPFlowExchange(
			ctx, conn, rcode, exchange, result,
		)
	}

	return result, nil
}

func appendUDPFlowExchange(
	ctx context.Context,
	conn net.Conn,
	rcode uint8,
	exchange udpDNSFlowExchange,
	current receipt.Counters,
) (receipt.Counters, error) {
	if err := ctx.Err(); err != nil {
		return receipt.Counters{}, err
	}

	counters, err := exchange(
		ctx,
		conn,
		udpFlowDNSName,
		rcode,
		netip.Addr{},
	)
	if err != nil {
		return receipt.Counters{}, err
	}

	if err := ctx.Err(); err != nil {
		return receipt.Counters{}, err
	}

	return accumulateDNSExchange(current, counters)
}
