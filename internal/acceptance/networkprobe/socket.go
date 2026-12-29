package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"
)

const probeSocketTimeout = 5 * time.Second

var errInvalidProbeSocket = errors.New("network probe: invalid socket operation")

// validProbeEndpoint identifies supported source-bound
// IPv4 socket acquisition parameters.
func validProbeEndpoint(
	network string,
	source netip.Addr,
	target netip.AddrPort,
) bool {
	return (network == "tcp4" || network == "udp4") &&
		source.Is4() &&
		!source.IsUnspecified() &&
		!source.IsMulticast() &&
		target.Addr().Is4() &&
		target.Port() != 0
}

// probeContextStatus observes cancellation and the effective
// operation deadline, including deadline notification races.
func probeContextStatus(
	ctx context.Context,
	deadline time.Time,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if !time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}

	return nil
}

// dialProbeNative performs a source-bound acquisition using the
// validated endpoint and bounded context supplied by the coordinator.
func dialProbeNative(
	ctx context.Context,
	network string,
	source netip.Addr,
	target netip.AddrPort,
) (net.Conn, error) {
	local := netip.AddrPortFrom(source, 0)
	dialer := net.Dialer{}

	switch network {
	case "tcp4":
		dialer.LocalAddr = net.TCPAddrFromAddrPort(local)
	case "udp4":
		dialer.LocalAddr = net.UDPAddrFromAddrPort(local)
	default:
		return nil, errInvalidProbeSocket
	}

	return dialer.DialContext(
		ctx,
		network,
		target.String(),
	)
}

// dialProbe acquires a source-bound TCP or UDP connection.
// Ownership transfers to the caller only after successful
// acquisition within the effective context deadline.
func dialProbe(
	ctx context.Context,
	network string,
	source netip.Addr,
	target netip.AddrPort,
) (net.Conn, error) {
	conn, observation := observeProbeSocketDialWith(
		ctx,
		network,
		source,
		target,
		dialProbeNative,
	)

	return conn, observation.legacyDialError()
}

// runProbeIO performs one exclusively owned socket operation.
//
// The caller retains socket ownership. Concurrent operations
// on the same connection must not use this deadline coordinator.
func runProbeIO(
	ctx context.Context,
	conn net.Conn,
	operation func(net.Conn) error,
) error {
	observation := observeProbeSocketIO(
		ctx,
		conn,
		operation,
	)

	return observation.legacyIOError()
}
