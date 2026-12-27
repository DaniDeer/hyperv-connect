package networkprobe

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"syscall"
)

const udpRefusalMaxErrorDepth = 16

// explicitUDPRefusal accepts a single wrapped operating
// system refusal, not an aggregate of unrelated failures.
func explicitUDPRefusal(err error) bool {
	for depth := 0; err != nil && depth < udpRefusalMaxErrorDepth; depth++ {
		next := errors.Unwrap(err)

		if next != nil {
			err = next
			continue
		}

		// Reject aggregate errors before inspecting the terminal
		// error of a single wrapped operating system failure.
		var aggregate interface {
			Unwrap() []error
		}

		if errors.As(err, &aggregate) {
			return false
		}

		var errno syscall.Errno

		return errors.As(err, &errno) &&
			errno == syscall.ECONNREFUSED
	}

	return false
}

// writeUDPDenialRequest distinguishes an actual datagram
// refusal from deadline setup or restoration failures.
func writeUDPDenialRequest(
	ctx context.Context,
	conn net.Conn,
	request []byte,
) (bool, error) {
	refused := false

	err := runProbeIO(ctx, conn, func(actual net.Conn) error {
		written, err := actual.Write(request)

		if written == 0 && explicitUDPRefusal(err) {
			refused = true
			return nil
		}

		if err != nil {
			return err
		}

		if written != len(request) {
			return io.ErrShortWrite
		}

		return nil
	})

	return refused, err
}

// readUDPDenialResponse accepts only explicit refusal before
// any response data. Every received datagram is unexpected.
func readUDPDenialResponse(
	ctx context.Context,
	conn net.Conn,
) error {
	return runProbeIO(ctx, conn, func(actual net.Conn) error {
		var buffer [1]byte

		received, err := actual.Read(buffer[:])

		if received == 0 && explicitUDPRefusal(err) {
			return nil
		}

		if err != nil {
			return err
		}

		return errUDPProbeFailed
	})
}

// observeUDPDenial qualifies one request attempt without
// retrying or transferring ownership of the supplied socket.
func observeUDPDenial(
	ctx context.Context,
	conn net.Conn,
	request []byte,
) error {
	refused, err := writeUDPDenialRequest(ctx, conn, request)
	if err != nil {
		return err
	}

	if refused {
		return nil
	}

	return readUDPDenialResponse(ctx, conn)
}

func probeUDPDenied(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
) error {
	return probeUDPDeniedWith(
		ctx,
		source,
		target,
		dialProbe,
		rand.Reader,
	)
}

// probeUDPDeniedWith qualifies explicit UDP connection
// refusal and releases the exclusively owned probe socket.
func probeUDPDeniedWith(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	dial udpProbeDial,
	entropy io.Reader,
) error {
	if ctx == nil ||
		dial == nil ||
		entropy == nil ||
		!validProbeEndpoint("udp4", source, target) {
		return errInvalidProbeSocket
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	var transaction [2]byte

	if _, err := io.ReadFull(entropy, transaction[:]); err != nil {
		return errors.Join(errInvalidDNSProbe, err)
	}

	request, err := newDNSQuery(
		binary.BigEndian.Uint16(transaction[:]),
		"example.invalid",
	)
	if err != nil {
		return err
	}

	conn, err := acquireUDPSocket(ctx, source, target, dial)
	if err != nil {
		return err
	}

	err = observeUDPDenial(ctx, conn, request)

	return errors.Join(err, conn.Close(), ctx.Err())
}
