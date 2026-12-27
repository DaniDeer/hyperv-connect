package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
)

type localServiceAcquire func(
	context.Context,
	netip.Addr,
	netip.AddrPort,
) (net.Conn, error)

type localServiceExchange func(context.Context, net.Conn) error

type localServiceDNSExchange func(
	context.Context,
	net.Conn,
	string,
	uint8,
	netip.Addr,
) error

func acquireLocalTCPService(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
) (net.Conn, error) {
	return openAuthorizedTCP(ctx, source, target, false)
}

func acquireLocalUDPService(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
) (net.Conn, error) {
	return acquireUDPSocket(ctx, source, target, dialProbe)
}

// exchangeLocalUDPDNS adapts the qualified UDP DNS exchange
// without attributing local connectivity traffic to flow counters.
func exchangeLocalUDPDNS(
	ctx context.Context,
	conn net.Conn,
	name string,
	rcode uint8,
	address netip.Addr,
) error {
	_, err := exchangeUDPDNS(ctx, conn, name, rcode, address)

	return err
}

func probeLocalHTTP(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
) error {
	return probeLocalHTTPWith(
		ctx,
		source,
		target,
		acquireLocalTCPService,
		exchangeHTTPProbe,
	)
}

func probeLocalUDPDNS(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	name string,
	address netip.Addr,
) error {
	return probeLocalDNSWith(
		ctx,
		source,
		target,
		name,
		address,
		acquireLocalUDPService,
		exchangeLocalUDPDNS,
	)
}

func probeLocalTCPDNS(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	name string,
	address netip.Addr,
) error {
	return probeLocalDNSWith(
		ctx,
		source,
		target,
		name,
		address,
		acquireLocalTCPService,
		exchangeTCPDNS,
	)
}

func probeLocalHTTPWith(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	acquire localServiceAcquire,
	exchange localServiceExchange,
) error {
	return probeLocalServiceWith(
		ctx,
		source,
		target,
		acquire,
		exchange,
	)
}

func probeLocalDNSWith(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	name string,
	address netip.Addr,
	acquire localServiceAcquire,
	exchange localServiceDNSExchange,
) error {
	if exchange == nil {
		return errInvalidProbeSocket
	}

	_, validName := canonicalDNSName(name)

	if !validName || !validSystemDNSAddress(address) {
		return errInvalidDNSProbe
	}

	return probeLocalServiceWith(
		ctx,
		source,
		target,
		acquire,
		func(ctx context.Context, conn net.Conn) error {
			return exchange(ctx, conn, name, 0, address)
		},
	)
}

// probeLocalServiceWith owns every non-nil acquired connection,
// including connections returned with an inconsistent error result.
func probeLocalServiceWith(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	acquire localServiceAcquire,
	exchange localServiceExchange,
) (resultErr error) {
	if ctx == nil ||
		acquire == nil ||
		exchange == nil ||
		!validProbeEndpoint("tcp4", source, target) {
		return errInvalidProbeSocket
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	conn, err := acquire(ctx, source, target)

	if conn != nil {
		defer func() {
			resultErr = errors.Join(
				resultErr,
				conn.Close(),
				ctx.Err(),
			)
		}()
	}

	if err != nil {
		return err
	}

	if conn == nil {
		return errInvalidProbeSocket
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	return exchange(ctx, conn)
}
