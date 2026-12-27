package networkprobe

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"syscall"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

const heldUDPObservationWindow = 5 * time.Second

var errHeldUDPObservationFailed = errors.New(
	"held UDP observation failed",
)

// writeHeldUDPRequest observes refusal only when it originates
// from the actual datagram write and no bytes were written.
func writeHeldUDPRequest(
	ctx context.Context,
	conn net.Conn,
	request []byte,
	window time.Duration,
) (bool, error) {
	bounded, cancel := context.WithTimeout(ctx, window)
	defer cancel()

	var refused bool

	err := runProbeIO(
		bounded,
		conn,
		func(socket net.Conn) error {
			n, writeErr := socket.Write(request)

			if n == 0 && writeErr != nil {
				if errors.Is(
					heldTCPReadTerminal(writeErr),
					syscall.ECONNREFUSED,
				) {
					refused = true

					return nil
				}

				return writeErr
			}

			if n != len(request) {
				return errors.Join(
					io.ErrShortWrite,
					writeErr,
				)
			}

			return writeErr
		},
	)

	if err != nil {
		return false, err
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return false, err
	}

	return refused, nil
}

// readHeldUDPResponse distinguishes an explicitly observed
// socket refusal or complete receive timeout from deadline
// setup, cancellation, and cleanup failures.
func readHeldUDPResponse(
	ctx context.Context,
	conn net.Conn,
	window time.Duration,
) ([]byte, bool, error) {
	bounded, cancel := context.WithTimeout(ctx, window)
	defer cancel()

	deadline, _ := bounded.Deadline()

	var (
		response []byte
		refused  bool
		timedOut bool
	)

	err := runProbeIO(
		bounded,
		conn,
		func(socket net.Conn) error {
			var buffer [udpProbeMaxDatagramSize + 1]byte

			n, readErr := socket.Read(buffer[:])

			if status := tcpProbeStatus(ctx); status != nil {
				return status
			}

			if readErr != nil {
				if n != 0 {
					return readErr
				}

				terminal := heldTCPReadTerminal(readErr)

				switch {
				case errors.Is(
					terminal,
					syscall.ECONNREFUSED,
				):
					refused = true

					return nil

				case errors.Is(
					terminal,
					os.ErrDeadlineExceeded,
				) && !time.Now().Before(deadline):
					timedOut = true

					return nil

				default:
					return readErr
				}
			}

			if n <= 0 || n > udpProbeMaxDatagramSize {
				return errHeldUDPObservationFailed
			}

			response = buffer[:n]

			return nil
		},
	)

	if status := tcpProbeStatus(ctx); status != nil {
		return nil, false, errors.Join(status, err)
	}

	if timedOut {
		// Expiration of the receive context is expected here.
		// The coordinator must report only that expiration,
		// without an additional interrupt or reset failure.
		if errors.Is(
			heldTCPReadTerminal(err),
			context.DeadlineExceeded,
		) {
			return nil, true, nil
		}

		return nil, false, errors.Join(
			errHeldUDPObservationFailed,
			err,
		)
	}

	if err != nil {
		return nil, false, err
	}

	if refused {
		return nil, true, nil
	}

	return response, false, nil
}

// observeHeldUDPDNS observes the existing, exclusively owned
// UDP socket through a correlated DNS exchange.
//
// A valid response returns one successful exchange and false.
// An explicitly observed network refusal or complete receive
// timeout returns zero counters and true.
//
// Inconclusive observations return zero counters, false,
// and an error. The caller retains socket ownership.
func observeHeldUDPDNS(
	ctx context.Context,
	conn net.Conn,
	rcode uint8,
) (receipt.Counters, bool, error) {
	return observeHeldUDPDNSWith(
		ctx,
		conn,
		rcode,
		rand.Reader,
		heldUDPObservationWindow,
	)
}

func observeHeldUDPDNSWith(
	ctx context.Context,
	conn net.Conn,
	rcode uint8,
	entropy io.Reader,
	window time.Duration,
) (receipt.Counters, bool, error) {
	if ctx == nil ||
		conn == nil ||
		entropy == nil ||
		window <= 0 ||
		window > heldUDPObservationWindow {
		return receipt.Counters{}, false,
			errHeldUDPObservationFailed
	}

	expected := dnsExpectation{
		name:  udpFlowDNSName,
		rcode: rcode,
	}

	if !expected.valid() {
		return receipt.Counters{}, false,
			errInvalidDNSProbe
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return receipt.Counters{}, false, err
	}

	var transaction [2]byte

	if _, err := io.ReadFull(entropy, transaction[:]); err != nil {
		return receipt.Counters{}, false,
			errors.Join(errInvalidDNSProbe, err)
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return receipt.Counters{}, false, err
	}

	expected.transactionID = binary.BigEndian.Uint16(
		transaction[:],
	)

	request, err := newDNSQuery(
		expected.transactionID,
		expected.name,
	)
	if err != nil {
		return receipt.Counters{}, false, err
	}

	unavailable, err := writeHeldUDPRequest(
		ctx,
		conn,
		request,
		window,
	)
	if err != nil || unavailable {
		return receipt.Counters{}, unavailable, err
	}

	response, unavailable, err := readHeldUDPResponse(
		ctx,
		conn,
		window,
	)
	if err != nil || unavailable {
		return receipt.Counters{}, unavailable, err
	}

	if err := validateDNSResponse(response, expected); err != nil {
		return receipt.Counters{}, false, err
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return receipt.Counters{}, false, err
	}

	return receipt.Counters{
		SentDatagrams:     1,
		ReceivedDatagrams: 1,
		SentBytes:         int64(len(request)),
		ReceivedBytes:     int64(len(response)),
	}, false, nil
}
