package networkprobe

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
)

const tcpDNSFrameHeaderSize = 2

// writeTCPDNSFrame writes one complete length-prefixed DNS message.
func writeTCPDNSFrame(conn net.Conn, message []byte) error {
	if len(message) < dnsHeaderSize ||
		len(message) > dnsMaxWireSize {
		return errInvalidDNSProbe
	}

	frame := make([]byte, tcpDNSFrameHeaderSize+len(message))

	binary.BigEndian.PutUint16(
		frame[:tcpDNSFrameHeaderSize],
		uint16(len(message)), // #nosec G115 -- DNS message length validated before conversion.
	)

	copy(frame[tcpDNSFrameHeaderSize:], message)

	written, err := conn.Write(frame)
	if err != nil {
		return err
	}

	if written != len(frame) {
		return io.ErrShortWrite
	}

	return nil
}

// readTCPDNSFrame reads exactly one DNS frame without consuming
// bytes belonging to a subsequent frame.
func readTCPDNSFrame(conn net.Conn) ([]byte, error) {
	var header [tcpDNSFrameHeaderSize]byte

	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return nil, err
	}

	size := int(binary.BigEndian.Uint16(header[:]))

	if size < dnsHeaderSize {
		return nil, errInvalidDNSProbe
	}

	message := make([]byte, size)

	if _, err := io.ReadFull(conn, message); err != nil {
		return nil, err
	}

	return message, nil
}

// exchangeTCPDNS validates one length-prefixed DNS exchange.
// The supplied TCP connection remains owned by the caller.
func exchangeTCPDNS(
	ctx context.Context,
	conn net.Conn,
	name string,
	rcode uint8,
	address netip.Addr,
) error {
	return exchangeTCPDNSWith(
		ctx,
		conn,
		name,
		rcode,
		address,
		rand.Reader,
	)
}

func exchangeTCPDNSWith(
	ctx context.Context,
	conn net.Conn,
	name string,
	rcode uint8,
	address netip.Addr,
	entropy io.Reader,
) error {
	if conn == nil {
		return errInvalidProbeSocket
	}

	expected, request, err := prepareTCPDNSRequest(
		ctx, name, rcode, address, entropy,
	)
	if err != nil {
		return err
	}

	err = runProbeIO(ctx, conn, func(socket net.Conn) error {
		if err := writeTCPDNSFrame(socket, request); err != nil {
			return err
		}

		return readTCPDNSResponse(socket, expected)
	})
	if err != nil {
		return err
	}

	return ctx.Err()
}
