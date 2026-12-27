package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"syscall"
	"time"
)

const (
	tcpAdmissionMaxAttempts = 8
	tcpAdmissionTimeout     = 10 * time.Second
	tcpRetryInitial         = 100 * time.Millisecond
	tcpRetryMaximum         = 500 * time.Millisecond
)

var errTCPProbeFailed = errors.New("network probe: TCP qualification failed")

type tcpProbeDial func(
	context.Context,
	string,
	netip.Addr,
	netip.AddrPort,
) (net.Conn, error)

type tcpProbeWait func(context.Context, time.Duration) error

// tcpProbeStatus observes cancellation and an optional
// effective deadline before accepting a probe result.
func tcpProbeStatus(ctx context.Context) error {
	if deadline, ok := ctx.Deadline(); ok {
		return probeContextStatus(ctx, deadline)
	}

	return ctx.Err()
}

// isTCPRefusal identifies explicit refusal without treating
// cancellation or inconsistent acquisition as policy evidence.
func isTCPRefusal(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED) &&
		!errors.Is(err, context.Canceled) &&
		!errors.Is(err, context.DeadlineExceeded) &&
		!errors.Is(err, errTCPProbeFailed)
}

func waitTCPRetry(ctx context.Context, delay time.Duration) error {
	if err := tcpProbeStatus(ctx); err != nil {
		return err
	}

	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return tcpProbeStatus(ctx)
	}
}

// acquireTCPSocket transfers ownership only after a coherent
// acquisition result and successful context validation.
func acquireTCPSocket(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	dial tcpProbeDial,
) (net.Conn, error) {
	if err := tcpProbeStatus(ctx); err != nil {
		return nil, err
	}

	conn, err := dial(ctx, "tcp4", source, target)

	if status := tcpProbeStatus(ctx); status != nil {
		if conn != nil {
			return nil, errors.Join(status, conn.Close())
		}

		return nil, status
	}

	if conn != nil && err != nil {
		return nil, errors.Join(
			errTCPProbeFailed,
			err,
			conn.Close(),
		)
	}

	if conn == nil && err == nil {
		return nil, errTCPProbeFailed
	}

	return conn, err
}

func openAuthorizedTCP(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	waitForRelease bool,
) (net.Conn, error) {
	return openAuthorizedTCPWith(
		ctx,
		source,
		target,
		waitForRelease,
		dialProbe,
		waitTCPRetry,
	)
}

// openAuthorizedTCPWith permits bounded readmission retries
// only after explicit TCP connection refusal.
func openAuthorizedTCPWith(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	waitForRelease bool,
	dial tcpProbeDial,
	wait tcpProbeWait,
) (net.Conn, error) {
	if ctx == nil ||
		dial == nil ||
		wait == nil ||
		!validProbeEndpoint("tcp4", source, target) {
		return nil, errInvalidProbeSocket
	}

	if !waitForRelease {
		return acquireTCPSocket(ctx, source, target, dial)
	}

	bounded, cancel := context.WithTimeout(ctx, tcpAdmissionTimeout)
	defer cancel()

	deadline, _ := bounded.Deadline()
	delay := tcpRetryInitial

	for attempt := 0; attempt < tcpAdmissionMaxAttempts; attempt++ {
		conn, err := acquireTCPSocket(
			bounded,
			source,
			target,
			dial,
		)

		if err == nil {
			return conn, nil
		}

		if status := tcpProbeStatus(bounded); status != nil {
			return nil, status
		}

		if !isTCPRefusal(err) || attempt+1 == tcpAdmissionMaxAttempts {
			return nil, err
		}

		remaining := time.Until(deadline)

		if remaining <= 0 {
			return nil, context.DeadlineExceeded
		}

		if err := wait(bounded, min(delay, remaining)); err != nil {
			return nil, err
		}

		delay = min(delay*2, tcpRetryMaximum)
	}

	return nil, errTCPProbeFailed
}

func probeTCP(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	denied bool,
	waitForRelease bool,
) error {
	return probeTCPWith(
		ctx,
		source,
		target,
		denied,
		waitForRelease,
		dialProbe,
		waitTCPRetry,
	)
}

// probeTCPWith qualifies one TCP admission or rejection
// observation and releases any successfully acquired socket.
func probeTCPWith(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
	denied bool,
	waitForRelease bool,
	dial tcpProbeDial,
	wait tcpProbeWait,
) error {
	if denied && waitForRelease {
		return errInvalidProbeSocket
	}

	conn, err := openAuthorizedTCPWith(
		ctx,
		source,
		target,
		waitForRelease,
		dial,
		wait,
	)

	if err != nil {
		if denied && isTCPRefusal(err) {
			return tcpProbeStatus(ctx)
		}

		return err
	}

	closeErr := conn.Close()
	status := tcpProbeStatus(ctx)

	if denied {
		return errors.Join(errTCPProbeFailed, closeErr, status)
	}

	return errors.Join(closeErr, status)
}
