package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"reflect"
	"time"
)

const localCapacitySendTimeout = 2 * time.Second

type localCapacityOperations[T any] struct {
	acquire       localServiceAcquire
	exchangeFirst localServiceExchange
	sendSecond    func(context.Context, net.Conn) (T, error)
	observeSecond localServiceExchange
	verifyFirst   localServiceExchange
	receiveSecond func(context.Context, net.Conn, T) error
}

func (operations localCapacityOperations[T]) valid() bool {
	return operations.acquire != nil &&
		operations.exchangeFirst != nil &&
		operations.sendSecond != nil &&
		operations.observeSecond != nil &&
		operations.receiveSecond != nil
}

func probeLocalHTTPCapacity(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
) error {
	return probeLocalCapacityWith(
		ctx,
		source,
		target,
		localCapacityOperations[struct{}]{
			acquire:       acquireLocalTCPService,
			exchangeFirst: exchangeHTTPProbe,
			observeSecond: observeTCPQuiet,

			sendSecond: func(ctx context.Context, conn net.Conn) (struct{}, error) {
				return struct{}{}, sendHTTPProbeRequest(ctx, conn)
			},

			receiveSecond: func(ctx context.Context, conn net.Conn, _ struct{}) error {
				return receiveHTTPProbeResponse(ctx, conn)
			},
		},
	)
}

func probeLocalTCPDNSCapacity(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	name string,
	address netip.Addr,
) error {
	_, validName := canonicalDNSName(name)

	if !validName || !validSystemDNSAddress(address) {
		return errInvalidDNSProbe
	}

	exchange := func(ctx context.Context, conn net.Conn) error {
		return exchangeTCPDNS(ctx, conn, name, 0, address)
	}

	return probeLocalCapacityWith(
		ctx,
		source,
		target,
		localCapacityOperations[dnsExpectation]{
			acquire:       acquireLocalTCPService,
			exchangeFirst: exchange,
			observeSecond: observeTCPQuiet,
			verifyFirst:   exchange,

			sendSecond: func(ctx context.Context, conn net.Conn) (dnsExpectation, error) {
				return sendTCPDNSRequest(ctx, conn, name, 0, address)
			},

			receiveSecond: receiveTCPDNSResponse,
		},
	)
}

func runLocalCapacityStep(
	ctx context.Context,
	conn net.Conn,
	step localServiceExchange,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	return errors.Join(step(ctx, conn), ctx.Err())
}

func sendLocalCapacityRequest[T any](
	ctx context.Context,
	conn net.Conn,
	send func(context.Context, net.Conn) (T, error),
) (T, error) {
	var zero T

	if err := ctx.Err(); err != nil {
		return zero, err
	}

	bounded, cancel := context.WithTimeout(ctx, localCapacitySendTimeout)
	defer cancel()

	token, err := send(bounded, conn)

	if err = errors.Join(err, bounded.Err()); err != nil {
		return zero, err
	}

	return token, nil
}

// sameLocalCapacitySocket rejects aliasing of comparable socket
// identities without comparing uncomparable interface values.
func sameLocalCapacitySocket(first, second net.Conn) bool {
	return first != nil &&
		second != nil &&
		reflect.ValueOf(first).Comparable() &&
		first == second
}

// probeLocalCapacityWith owns both acquired sockets and releases
// the first exactly once before receiving the waiting response.
func probeLocalCapacityWith[T any](
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	operations localCapacityOperations[T],
) (resultErr error) {
	if ctx == nil ||
		!operations.valid() ||
		!validProbeEndpoint("tcp4", source, target) {
		return errInvalidProbeSocket
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	first, err := operations.acquire(ctx, source, target)

	defer func() {
		if first != nil {
			resultErr = errors.Join(resultErr, first.Close())
		}

		resultErr = errors.Join(resultErr, ctx.Err())
	}()

	if err != nil {
		return err
	}

	if first == nil {
		return errInvalidProbeSocket
	}

	if err := runLocalCapacityStep(
		ctx, first, operations.exchangeFirst,
	); err != nil {
		return err
	}

	second, err := operations.acquire(ctx, source, target)

	if sameLocalCapacitySocket(first, second) {
		return errors.Join(errInvalidProbeSocket, err)
	}

	if second != nil {
		defer func() {
			resultErr = errors.Join(resultErr, second.Close())
		}()
	}

	if err != nil {
		return err
	}

	if second == nil {
		return errInvalidProbeSocket
	}

	token, err := sendLocalCapacityRequest(
		ctx, second, operations.sendSecond,
	)
	if err != nil {
		return err
	}

	if err := runLocalCapacityStep(
		ctx, second, operations.observeSecond,
	); err != nil {
		return err
	}

	if operations.verifyFirst != nil {
		if err := runLocalCapacityStep(
			ctx, first, operations.verifyFirst,
		); err != nil {
			return err
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	releasing := first
	first = nil

	if err := releasing.Close(); err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	return operations.receiveSecond(ctx, second, token)
}
