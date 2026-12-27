package networkprobe

import (
	"context"
	"errors"
	"time"
)

const (
	heldFlowMaxLifetime       = 600 * time.Second
	heldFlowKeepaliveInterval = 15 * time.Second
)

var (
	errHeldFlowLifecycleUnavailable = errors.New(
		"held flow lifecycle unavailable",
	)

	errHeldFlowLifetimeExceeded = errors.New(
		"held flow lifetime exceeded",
	)
)

type heldFlowLifecycleMode uint8

const (
	heldFlowRecovery heldFlowLifecycleMode = iota + 1
	heldFlowShutdown
)

type heldFlowTransportObservation struct {
	tcpClosed      bool
	udpUnavailable bool
}

type heldFlowLifecycleOperations struct {
	now        func() time.Time
	pollTCP    func(context.Context, time.Duration) (bool, error)
	observeUDP func(context.Context) (bool, error)
	wait       func(context.Context, time.Duration) error
}

func (ops heldFlowLifecycleOperations) valid() bool {
	return ops.now != nil &&
		ops.pollTCP != nil &&
		ops.observeUDP != nil &&
		ops.wait != nil
}

// heldFlowLifecycleStatus distinguishes cancellation of the
// coordinating operation from expiration of the held flow.
func heldFlowLifecycleStatus(
	parent context.Context,
	bounded context.Context,
	now time.Time,
	deadline time.Time,
) error {
	if err := tcpProbeStatus(parent); err != nil {
		return err
	}

	status := tcpProbeStatus(bounded)

	if !now.Before(deadline) || status != nil {
		return errors.Join(
			errHeldFlowLifetimeExceeded,
			status,
		)
	}

	return nil
}

// heldFlowLifecycleReleased checks the coordinating release
// signal without blocking transport observation.
func heldFlowLifecycleReleased(
	release <-chan struct{},
) bool {
	select {
	case <-release:
		return true

	default:
		return false
	}
}

// runHeldFlowLifecycle observes an already acquired flow.
//
// Recovery requires an explicit release signal from its
// coordinating owner. Shutdown requires independent TCP
// termination and UDP unavailability observations.
//
// This operation does not release sockets or verify receipts.
func runHeldFlowLifecycle(
	ctx context.Context,
	flow *heldNetworkFlow,
	mode heldFlowLifecycleMode,
	release <-chan struct{},
) (heldFlowTransportObservation, error) {
	if flow == nil ||
		flow.closed ||
		flow.tcp == nil ||
		flow.udp == nil ||
		!validDNSCounters(flow.counters) ||
		flow.rcode > 15 {
		return heldFlowTransportObservation{},
			errHeldFlowLifecycleUnavailable
	}

	return runHeldFlowLifecycleWith(
		ctx,
		mode,
		release,
		heldFlowLifecycleOperations{
			now:        time.Now,
			pollTCP:    flow.PollTCP,
			observeUDP: flow.ObserveUDP,
			wait:       waitProbeDelay,
		},
	)
}

func runHeldFlowLifecycleWith(
	ctx context.Context,
	mode heldFlowLifecycleMode,
	release <-chan struct{},
	ops heldFlowLifecycleOperations,
) (heldFlowTransportObservation, error) {
	if ctx == nil ||
		!ops.valid() ||
		(mode != heldFlowRecovery &&
			mode != heldFlowShutdown) ||
		(mode == heldFlowRecovery && release == nil) ||
		(mode == heldFlowShutdown && release != nil) {
		return heldFlowTransportObservation{},
			errHeldFlowLifecycleUnavailable
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return heldFlowTransportObservation{}, err
	}

	bounded, cancel := context.WithTimeout(
		ctx,
		heldFlowMaxLifetime,
	)
	defer cancel()

	started := ops.now()
	deadline := started.Add(heldFlowMaxLifetime)
	previous := started

	nextKeepalive := started.Add(
		heldFlowKeepaliveInterval,
	)

	var observed heldFlowTransportObservation

	for {
		now := ops.now()

		if now.Before(previous) {
			return heldFlowTransportObservation{},
				errHeldFlowLifecycleUnavailable
		}

		if err := heldFlowLifecycleStatus(
			ctx, bounded, now, deadline,
		); err != nil {
			return heldFlowTransportObservation{}, err
		}

		if mode == heldFlowRecovery &&
			heldFlowLifecycleReleased(release) {
			return observed, nil
		}

		if mode == heldFlowShutdown &&
			observed.tcpClosed &&
			observed.udpUnavailable {
			return observed, nil
		}

		keepalive := !observed.udpUnavailable &&
			(mode != heldFlowRecovery ||
				!observed.tcpClosed)

		if keepalive && !now.Before(nextKeepalive) {
			unavailable, err := ops.observeUDP(bounded)

			completed := ops.now()

			if completed.Before(now) {
				return heldFlowTransportObservation{},
					errors.Join(
						errHeldFlowLifecycleUnavailable,
						err,
					)
			}

			status := heldFlowLifecycleStatus(
				ctx,
				bounded,
				completed,
				deadline,
			)

			if err = errors.Join(err, status); err != nil {
				return heldFlowTransportObservation{}, err
			}

			observed.udpUnavailable = unavailable
			previous = completed

			// Schedule from completion rather than from
			// the original due time. Never catch up by
			// sending a burst of overdue keepalives.
			nextKeepalive = completed.Add(
				heldFlowKeepaliveInterval,
			)

			continue
		}

		window := min(
			heldTCPPollWindow,
			deadline.Sub(now),
		)

		if keepalive {
			window = min(
				window,
				nextKeepalive.Sub(now),
			)
		}

		var err error

		if observed.tcpClosed {
			err = ops.wait(bounded, window)
		} else {
			observed.tcpClosed, err = ops.pollTCP(
				bounded,
				window,
			)
		}

		completed := ops.now()

		if completed.Before(now) {
			return heldFlowTransportObservation{},
				errors.Join(
					errHeldFlowLifecycleUnavailable,
					err,
				)
		}

		status := heldFlowLifecycleStatus(
			ctx,
			bounded,
			completed,
			deadline,
		)

		if err = errors.Join(err, status); err != nil {
			return heldFlowTransportObservation{}, err
		}

		previous = completed
	}
}
