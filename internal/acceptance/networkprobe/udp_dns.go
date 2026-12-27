package networkprobe

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"net"
	"net/netip"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var errInvalidDNSCounters = errors.New("network probe: invalid DNS counters")

func exchangeUDPDNS(
	ctx context.Context,
	conn net.Conn,
	name string,
	rcode uint8,
	address netip.Addr,
) (receipt.Counters, error) {
	return exchangeUDPDNSWith(
		ctx,
		conn,
		name,
		rcode,
		address,
		rand.Reader,
	)
}

// exchangeUDPDNSWith returns counters only for one completed
// and independently validated DNS request-response exchange.
//
// The supplied socket remains owned by the caller.
func exchangeUDPDNSWith(
	ctx context.Context,
	conn net.Conn,
	name string,
	rcode uint8,
	address netip.Addr,
	entropy io.Reader,
) (receipt.Counters, error) {
	if ctx == nil || conn == nil || entropy == nil {
		return receipt.Counters{}, errInvalidProbeSocket
	}

	expected := dnsExpectation{
		name:    name,
		rcode:   rcode,
		address: address,
	}

	if !expected.valid() {
		return receipt.Counters{}, errInvalidDNSProbe
	}

	if err := ctx.Err(); err != nil {
		return receipt.Counters{}, err
	}

	var transaction [2]byte

	if _, err := io.ReadFull(entropy, transaction[:]); err != nil {
		return receipt.Counters{}, errors.Join(errInvalidDNSProbe, err)
	}

	expected.transactionID = binary.BigEndian.Uint16(transaction[:])

	request, err := newDNSQuery(expected.transactionID, expected.name)
	if err != nil {
		return receipt.Counters{}, err
	}

	response, err := exchangeUDP(ctx, conn, request)
	if err != nil {
		return receipt.Counters{}, err
	}

	if err := validateDNSResponse(response, expected); err != nil {
		return receipt.Counters{}, err
	}

	if err := ctx.Err(); err != nil {
		return receipt.Counters{}, err
	}

	return receipt.Counters{
		SentDatagrams:     1,
		ReceivedDatagrams: 1,
		SentBytes:         int64(len(request)),
		ReceivedBytes:     int64(len(response)),
	}, nil
}

// validDNSCounters identifies positive, balanced counters
// representing completed request-response exchanges.
func validDNSCounters(counters receipt.Counters) bool {
	return counters.SentDatagrams > 0 &&
		counters.ReceivedDatagrams == counters.SentDatagrams &&
		counters.SentBytes > 0 &&
		counters.ReceivedBytes > 0
}

// validSingleDNSExchange requires exactly one successfully
// completed request-response exchange.
func validSingleDNSExchange(counters receipt.Counters) bool {
	return validDNSCounters(counters) &&
		counters.SentDatagrams == 1
}

// accumulateDNSExchange returns a new counter value without
// modifying either input. Overflow invalidates the entire result.
func accumulateDNSExchange(
	current receipt.Counters,
	exchange receipt.Counters,
) (receipt.Counters, error) {
	if current != (receipt.Counters{}) && !validDNSCounters(current) {
		return receipt.Counters{}, errInvalidDNSCounters
	}

	if !validSingleDNSExchange(exchange) {
		return receipt.Counters{}, errInvalidDNSCounters
	}

	if current.SentDatagrams > math.MaxInt64-exchange.SentDatagrams ||
		current.ReceivedDatagrams > math.MaxInt64-exchange.ReceivedDatagrams ||
		current.SentBytes > math.MaxInt64-exchange.SentBytes ||
		current.ReceivedBytes > math.MaxInt64-exchange.ReceivedBytes {
		return receipt.Counters{}, errInvalidDNSCounters
	}

	return receipt.Counters{
		SentDatagrams:     current.SentDatagrams + exchange.SentDatagrams,
		ReceivedDatagrams: current.ReceivedDatagrams + exchange.ReceivedDatagrams,
		SentBytes:         current.SentBytes + exchange.SentBytes,
		ReceivedBytes:     current.ReceivedBytes + exchange.ReceivedBytes,
	}, nil
}
