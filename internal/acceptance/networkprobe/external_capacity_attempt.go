package networkprobe

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"syscall"
	"time"
)

const (
	externalCapacityAttemptTimeout = 2 * time.Second
	externalCapacityErrorMaxDepth  = 16
)

var errExternalCapacityAttemptFailed = errors.New(
	"network probe: external capacity observation failed",
)

// externalCapacityTerminal accepts a linear error chain,
// including single-entry errors.Join wrappers. Multiple causes
// cannot establish an unambiguous admission observation.
func externalCapacityTerminal(err error) error {
	for depth := 0; err != nil && depth < externalCapacityErrorMaxDepth; depth++ {
		if next := errors.Unwrap(err); next != nil {
			err = next
			continue
		}

		var aggregate interface {
			Unwrap() []error
		}

		if errors.As(err, &aggregate) {
			children := aggregate.Unwrap()

			if len(children) != 1 {
				return nil
			}

			err = children[0]
			continue
		}

		return err
	}

	return nil
}

func externalCapacityRefusal(err error) bool {
	return errors.Is(externalCapacityTerminal(err), syscall.ECONNREFUSED)
}

func externalCapacityTimeout(err error) bool {
	terminal := externalCapacityTerminal(err)

	return errors.Is(terminal, context.DeadlineExceeded) ||
		errors.Is(terminal, os.ErrDeadlineExceeded)
}

func externalCapacityContextStatus(ctx context.Context) error {
	if deadline, ok := ctx.Deadline(); ok {
		return probeContextStatus(ctx, deadline)
	}

	return ctx.Err()
}

func validExternalCapacityAttempt(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	acquire localServiceAcquire,
	window time.Duration,
) bool {
	return ctx != nil &&
		acquire != nil &&
		window > 0 &&
		window <= externalCapacityAttemptTimeout &&
		validProbeEndpoint("tcp4", source, target)
}

// classifyExternalCapacityAttempt requires an explicit refusal
// or a timeout that consumed the complete attempt lifetime.
func classifyExternalCapacityAttempt(
	parent context.Context,
	attempt context.Context,
	err error,
) error {
	if status := externalCapacityContextStatus(parent); status != nil {
		return errors.Join(status, err)
	}

	if externalCapacityRefusal(err) {
		return nil
	}

	if externalCapacityTimeout(err) &&
		errors.Is(
			externalCapacityContextStatus(attempt),
			context.DeadlineExceeded,
		) {
		return nil
	}

	return errors.Join(errExternalCapacityAttemptFailed, err)
}

func observeAdditionalTCPCapacity(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
) error {
	return observeAdditionalTCPCapacityWith(
		ctx, source, target,
		func(
			ctx context.Context,
			source netip.Addr,
			target netip.AddrPort,
		) (net.Conn, error) {
			return dialProbe(ctx, "tcp4", source, target)
		},
		externalCapacityAttemptTimeout,
	)
}

func observeAdditionalTCPCapacityWith(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	acquire localServiceAcquire,
	window time.Duration,
) error {
	if !validExternalCapacityAttempt(ctx, source, target, acquire, window) {
		return errInvalidProbeSocket
	}

	if err := externalCapacityContextStatus(ctx); err != nil {
		return err
	}

	attempt, cancel := context.WithTimeout(ctx, window)
	defer cancel()

	conn, err := acquire(attempt, source, target)

	if conn != nil {
		return errors.Join(
			errExternalCapacityAttemptFailed,
			err,
			conn.Close(),
			externalCapacityContextStatus(ctx),
		)
	}

	return classifyExternalCapacityAttempt(ctx, attempt, err)
}

// exchangeAdditionalUDPCapacity records negative observations
// only from the actual datagram operation, not deadline setup
// or deadline reset failures.
func exchangeAdditionalUDPCapacity(
	ctx context.Context,
	conn net.Conn,
	name string,
	rcode uint8,
	address netip.Addr,
) error {
	expected := dnsExpectation{
		name: name, rcode: rcode, address: address,
	}

	if !expected.valid() {
		return errInvalidDNSProbe
	}

	var transaction [2]byte

	if _, err := rand.Read(transaction[:]); err != nil {
		return errors.Join(errInvalidDNSProbe, err)
	}

	request, err := newDNSQuery(
		binary.BigEndian.Uint16(transaction[:]), name,
	)
	if err != nil {
		return err
	}

	var observed error

	err = runProbeIO(ctx, conn, func(socket net.Conn) error {
		n, writeErr := socket.Write(request)

		if writeErr != nil {
			if n == 0 && externalCapacityRefusal(writeErr) {
				observed = writeErr
				return nil
			}

			return writeErr
		}

		if n != len(request) {
			return io.ErrShortWrite
		}

		var response [udpProbeMaxDatagramSize + 1]byte

		n, readErr := socket.Read(response[:])

		if n == 0 &&
			readErr != nil &&
			(externalCapacityRefusal(readErr) ||
				externalCapacityTimeout(readErr)) {
			observed = readErr
			return nil
		}

		// Any returned datagram, including an empty or malformed
		// response, prevents a successful negative observation.
		return readErr
	})

	if observed == nil {
		if err != nil {
			return errors.Join(errExternalCapacityAttemptFailed, err)
		}

		return nil
	}

	if err != nil {
		if externalCapacityTimeout(err) &&
			externalCapacityTimeout(observed) &&
			errors.Is(
				externalCapacityContextStatus(ctx),
				context.DeadlineExceeded,
			) {
			return err
		}

		return errors.Join(
			errExternalCapacityAttemptFailed,
			err,
			observed,
		)
	}

	return observed
}

func observeAdditionalUDPCapacity(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	rcode uint8,
) error {
	return observeAdditionalUDPCapacityWith(
		ctx, source, target, rcode,
		acquireLocalUDPService,
		exchangeAdditionalUDPCapacity,
		externalCapacityAttemptTimeout,
	)
}

func observeAdditionalUDPCapacityWith(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	rcode uint8,
	acquire localServiceAcquire,
	exchange localServiceDNSExchange,
	window time.Duration,
) (resultErr error) {
	if exchange == nil ||
		!validExternalCapacityAttempt(ctx, source, target, acquire, window) {
		return errInvalidProbeSocket
	}

	if rcode > 15 {
		return errInvalidDNSProbe
	}

	if err := externalCapacityContextStatus(ctx); err != nil {
		return err
	}

	attempt, cancel := context.WithTimeout(ctx, window)
	defer cancel()

	conn, err := acquire(attempt, source, target)

	if conn != nil {
		defer func() {
			resultErr = errors.Join(
				resultErr,
				conn.Close(),
				externalCapacityContextStatus(ctx),
			)
		}()
	}

	// An acquisition failure does not establish that a UDP
	// request reached the flow admission boundary.
	if err != nil || conn == nil {
		return errors.Join(errExternalCapacityAttemptFailed, err)
	}

	if err := externalCapacityContextStatus(attempt); err != nil {
		return err
	}

	err = exchange(
		attempt, conn, udpFlowDNSName, rcode, netip.Addr{},
	)

	return classifyExternalCapacityAttempt(ctx, attempt, err)
}
