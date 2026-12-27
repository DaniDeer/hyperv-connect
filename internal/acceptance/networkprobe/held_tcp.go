package networkprobe

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"syscall"
	"time"
)

const (
	heldTCPPollWindow    = time.Second
	heldTCPReadLimit     = 64 * 1024
	heldTCPMaxErrorDepth = 16
)

var errHeldTCPObservationFailed = errors.New(
	"held TCP observation failed",
)

// heldTCPReadTerminal identifies the terminal cause of a
// bounded, unambiguous read error chain.
//
// Aggregates containing multiple causes cannot establish
// remote connection termination.
func heldTCPReadTerminal(err error) error {
	for depth := 0; err != nil &&
		depth < heldTCPMaxErrorDepth; depth++ {
		if next := errors.Unwrap(err); next != nil {
			err = next
			continue
		}

		var aggregate interface {
			Unwrap() []error
		}

		if errors.As(err, &aggregate) {
			causes := aggregate.Unwrap()

			if len(causes) != 1 {
				return nil
			}

			err = causes[0]
			continue
		}

		return err
	}

	return nil
}

// pollHeldTCP observes an exclusively owned TCP connection.
//
// A successful observation reports whether remote termination
// was explicitly observed. An inconclusive observation must
// return an error rather than report successful termination.
//
// The caller retains connection ownership.
func pollHeldTCP(
	ctx context.Context,
	conn net.Conn,
	window time.Duration,
) (bool, error) {
	if ctx == nil ||
		conn == nil ||
		window <= 0 ||
		window > heldTCPPollWindow {
		return false, errHeldTCPObservationFailed
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return false, err
	}

	var closed bool

	err := runProbeIO(
		ctx,
		conn,
		func(socket net.Conn) error {
			deadline := time.Now().Add(window)
			readDeadline := deadline

			if parent, ok := ctx.Deadline(); ok &&
				parent.Before(readDeadline) {
				readDeadline = parent
			}

			if err := socket.SetReadDeadline(readDeadline); err != nil {
				return err
			}

			if err := tcpProbeStatus(ctx); err != nil {
				return err
			}

			var buffer [heldTCPReadLimit]byte

			n, readErr := socket.Read(buffer[:])

			if err := tcpProbeStatus(ctx); err != nil {
				return err
			}

			if n < 0 || n > len(buffer) {
				return errors.Join(
					errHeldTCPObservationFailed,
					readErr,
				)
			}

			if readErr == nil {
				if n == 0 {
					return errHeldTCPObservationFailed
				}

				return nil
			}

			terminal := heldTCPReadTerminal(readErr)

			switch {
			case errors.Is(terminal, io.EOF),
				errors.Is(terminal, syscall.ECONNRESET):
				closed = true

				return nil

			case n == 0 &&
				errors.Is(terminal, os.ErrDeadlineExceeded) &&
				!time.Now().Before(deadline):
				return nil

			default:
				return readErr
			}
		},
	)

	if err != nil {
		return false, err
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return false, err
	}

	return closed, nil
}
