package networkprobe

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/netip"
)

const (
	udpProbeMaxDatagramSize = 4096
	udpEchoPayloadSize      = 32
)

var errUDPProbeFailed = errors.New("network probe: UDP qualification failed")

type udpProbeDial func(
	context.Context,
	string,
	netip.Addr,
	netip.AddrPort,
) (net.Conn, error)

// writeUDPDatagram performs exactly one datagram write.
// Partial writes are never completed by sending another datagram.
func writeUDPDatagram(
	ctx context.Context,
	conn net.Conn,
	request []byte,
) error {
	return runProbeIO(ctx, conn, func(actual net.Conn) error {
		written, err := actual.Write(request)
		if err != nil {
			return err
		}

		if written != len(request) {
			return io.ErrShortWrite
		}

		return nil
	})
}

// readUDPDatagram receives exactly one datagram. The extra
// buffer byte detects responses exceeding the probe limit.
func readUDPDatagram(
	ctx context.Context,
	conn net.Conn,
) ([]byte, error) {
	var buffer [udpProbeMaxDatagramSize + 1]byte
	var response []byte

	err := runProbeIO(ctx, conn, func(actual net.Conn) error {
		received, err := actual.Read(buffer[:])
		if err != nil {
			return err
		}

		if received <= 0 || received > udpProbeMaxDatagramSize {
			return errUDPProbeFailed
		}

		response = buffer[:received:received]

		return nil
	})
	if err != nil {
		return nil, err
	}

	return response, nil
}

// exchangeUDP sends and receives one datagram without
// transferring or releasing the caller's socket ownership.
func exchangeUDP(
	ctx context.Context,
	conn net.Conn,
	request []byte,
) ([]byte, error) {
	if ctx == nil ||
		conn == nil ||
		len(request) == 0 ||
		len(request) > udpProbeMaxDatagramSize {
		return nil, errInvalidProbeSocket
	}

	if err := writeUDPDatagram(ctx, conn, request); err != nil {
		return nil, err
	}

	return readUDPDatagram(ctx, conn)
}

// acquireUDPSocket validates source-bound acquisition and
// transfers ownership only after a coherent result.
func acquireUDPSocket(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	dial udpProbeDial,
) (net.Conn, error) {
	if ctx == nil ||
		dial == nil ||
		!validProbeEndpoint("udp4", source, target) {
		return nil, errInvalidProbeSocket
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	conn, err := dial(ctx, "udp4", source, target)

	if status := ctx.Err(); status != nil {
		if conn != nil {
			return nil, errors.Join(status, conn.Close())
		}

		return nil, status
	}

	if conn != nil && err != nil {
		return nil, errors.Join(errUDPProbeFailed, err, conn.Close())
	}

	if conn == nil && err == nil {
		return nil, errUDPProbeFailed
	}

	return conn, err
}

func probeUDPEcho(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
) error {
	return probeUDPEchoWith(
		ctx,
		source,
		target,
		dialProbe,
		rand.Reader,
	)
}

// probeUDPEchoWith validates an exact randomized echo response
// and releases the exclusively owned probe socket.
func probeUDPEchoWith(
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

	var payload [udpEchoPayloadSize]byte

	if _, err := io.ReadFull(entropy, payload[:]); err != nil {
		return errors.Join(errUDPProbeFailed, err)
	}

	conn, err := acquireUDPSocket(ctx, source, target, dial)
	if err != nil {
		return err
	}

	response, err := exchangeUDP(ctx, conn, payload[:])

	if err == nil && !bytes.Equal(response, payload[:]) {
		err = errUDPProbeFailed
	}

	return errors.Join(err, conn.Close(), ctx.Err())
}
