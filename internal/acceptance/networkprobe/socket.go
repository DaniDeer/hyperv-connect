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

// dialProbe acquires a source-bound TCP or UDP connection.
// Ownership transfers to the caller only after successful
// acquisition within the effective context deadline.
func dialProbe(
	ctx context.Context,
	network string,
	source netip.Addr,
	target netip.AddrPort,
) (net.Conn, error) {
	if ctx == nil || !validProbeEndpoint(network, source, target) {
		return nil, errInvalidProbeSocket
	}

	bounded, cancel := context.WithTimeout(ctx, probeSocketTimeout)
	defer cancel()

	if err := bounded.Err(); err != nil {
		return nil, err
	}

	local := netip.AddrPortFrom(source, 0)
	dialer := net.Dialer{}

	switch network {
	case "tcp4":
		dialer.LocalAddr = net.TCPAddrFromAddrPort(local)
	case "udp4":
		dialer.LocalAddr = net.UDPAddrFromAddrPort(local)
	}

	conn, err := dialer.DialContext(
		bounded,
		network,
		target.String(),
	)

	deadline, _ := bounded.Deadline()

	if status := probeContextStatus(bounded, deadline); status != nil {
		if conn != nil {
			return nil, errors.Join(status, conn.Close())
		}

		return nil, status
	}

	if err != nil {
		return nil, err
	}

	return conn, nil
}

// runProbeIO performs one exclusively owned socket operation.
//
// The caller retains socket ownership. Concurrent operations
// on the same connection must not use this deadline coordinator.
func runProbeIO(
	ctx context.Context,
	conn net.Conn,
	operation func(net.Conn) error,
) (result error) {
	if ctx == nil || conn == nil || operation == nil {
		return errInvalidProbeSocket
	}

	bounded, cancel := context.WithTimeout(ctx, probeSocketTimeout)
	defer cancel()

	if err := bounded.Err(); err != nil {
		return err
	}

	deadline, _ := bounded.Deadline()

	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}

	interrupted := make(chan error, 1)

	stop := context.AfterFunc(bounded, func() {
		interrupted <- conn.SetDeadline(time.Now())
	})

	defer func() {
		var interruptErr error

		// If cancellation started, wait for its deadline update
		// before clearing the temporary operation deadline.
		if !stop() {
			interruptErr = <-interrupted
		}

		if status := probeContextStatus(bounded, deadline); status != nil {
			result = status
		}

		result = errors.Join(
			result,
			interruptErr,
			conn.SetDeadline(time.Time{}),
		)
	}()

	return operation(conn)
}
