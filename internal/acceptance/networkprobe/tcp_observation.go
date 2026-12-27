package networkprobe

import (
	"context"
	"errors"
	"net"
	"os"
	"time"
)

const tcpCapacityObservationWindow = time.Second

var errTCPCapacityObservationFailed = errors.New(
	"network probe: TCP capacity observation failed",
)

// observeTCPQuiet verifies that no response data or connection
// termination is observed during the complete capacity window.
func observeTCPQuiet(ctx context.Context, conn net.Conn) error {
	return observeTCPQuietFor(ctx, conn, tcpCapacityObservationWindow)
}

func observeTCPQuietFor(
	ctx context.Context,
	conn net.Conn,
	window time.Duration,
) error {
	if ctx == nil ||
		conn == nil ||
		window <= 0 ||
		window > tcpCapacityObservationWindow {
		return errInvalidProbeSocket
	}

	return runProbeIO(ctx, conn, func(socket net.Conn) error {
		deadline := time.Now().Add(window)

		// A shorter parent lifetime cannot establish a complete
		// capacity observation.
		if parentDeadline, ok := ctx.Deadline(); ok &&
			!parentDeadline.After(deadline) {
			return context.DeadlineExceeded
		}

		if err := socket.SetReadDeadline(deadline); err != nil {
			return err
		}

		// Cancellation may have occurred while installing the
		// observation-specific read deadline.
		if err := ctx.Err(); err != nil {
			return err
		}

		var observed [1]byte

		n, readErr := socket.Read(observed[:])

		if err := ctx.Err(); err != nil {
			return err
		}

		// Response data, EOF, unrelated errors and early timeouts
		// cannot establish a successful capacity observation.
		if n != 0 ||
			!errors.Is(readErr, os.ErrDeadlineExceeded) ||
			time.Now().Before(deadline) {
			return errors.Join(
				errTCPCapacityObservationFailed,
				readErr,
			)
		}

		return nil
	})
}
