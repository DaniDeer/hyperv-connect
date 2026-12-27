package networkprobe

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
)

// prepareTCPDNSRequest constructs an independently correlated
// DNS request without performing socket operations.
func prepareTCPDNSRequest(
	ctx context.Context,
	name string,
	rcode uint8,
	address netip.Addr,
	entropy io.Reader,
) (dnsExpectation, []byte, error) {
	if ctx == nil || entropy == nil {
		return dnsExpectation{}, nil, errInvalidProbeSocket
	}

	expected := dnsExpectation{
		name:    name,
		rcode:   rcode,
		address: address,
	}

	if !expected.valid() {
		return dnsExpectation{}, nil, errInvalidDNSProbe
	}

	if err := ctx.Err(); err != nil {
		return dnsExpectation{}, nil, err
	}

	var transaction [2]byte

	if _, err := io.ReadFull(entropy, transaction[:]); err != nil {
		return dnsExpectation{}, nil, errors.Join(errInvalidDNSProbe, err)
	}

	if err := ctx.Err(); err != nil {
		return dnsExpectation{}, nil, err
	}

	expected.transactionID = binary.BigEndian.Uint16(transaction[:])

	request, err := newDNSQuery(expected.transactionID, expected.name)
	if err != nil {
		return dnsExpectation{}, nil, err
	}

	return expected, request, nil
}

// readTCPDNSResponse reads and validates exactly one DNS frame.
func readTCPDNSResponse(conn net.Conn, expected dnsExpectation) error {
	response, err := readTCPDNSFrame(conn)
	if err != nil {
		return err
	}

	return validateDNSResponse(response, expected)
}

// sendTCPDNSRequest sends one DNS request and returns its
// independently correlated response expectation.
func sendTCPDNSRequest(
	ctx context.Context,
	conn net.Conn,
	name string,
	rcode uint8,
	address netip.Addr,
) (dnsExpectation, error) {
	return sendTCPDNSRequestWith(
		ctx, conn, name, rcode, address, rand.Reader,
	)
}

func sendTCPDNSRequestWith(
	ctx context.Context,
	conn net.Conn,
	name string,
	rcode uint8,
	address netip.Addr,
	entropy io.Reader,
) (dnsExpectation, error) {
	if conn == nil {
		return dnsExpectation{}, errInvalidProbeSocket
	}

	expected, request, err := prepareTCPDNSRequest(
		ctx, name, rcode, address, entropy,
	)
	if err != nil {
		return dnsExpectation{}, err
	}

	err = runProbeIO(ctx, conn, func(socket net.Conn) error {
		return writeTCPDNSFrame(socket, request)
	})
	if err != nil {
		return dnsExpectation{}, err
	}

	if err := ctx.Err(); err != nil {
		return dnsExpectation{}, err
	}

	return expected, nil
}

// receiveTCPDNSResponse validates the response associated
// with an already published DNS request.
func receiveTCPDNSResponse(
	ctx context.Context,
	conn net.Conn,
	expected dnsExpectation,
) error {
	if ctx == nil || conn == nil {
		return errInvalidProbeSocket
	}

	if !expected.valid() {
		return errInvalidDNSProbe
	}

	return runProbeIO(ctx, conn, func(socket net.Conn) error {
		return readTCPDNSResponse(socket, expected)
	})
}
