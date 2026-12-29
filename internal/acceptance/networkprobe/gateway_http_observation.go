package networkprobe

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"syscall"
)

// GatewayHTTPObservation represents an independently classified
// gateway HTTP observation, not an orchestration-level conclusion.
type GatewayHTTPObservation uint8

const (
	GatewayHTTPReachable GatewayHTTPObservation = iota + 1
	GatewayHTTPUnavailable
)

const gatewayHTTPObservationCauseLimit = 64

var (
	errInvalidGatewayHTTPObservation = errors.New(
		"invalid gateway HTTP observation",
	)
	errGatewayHTTPObservationFailed = errors.New(
		"gateway HTTP observation failed",
	)
)

type gatewayHTTPObservationAcquire func(
	context.Context,
	string,
	netip.Addr,
	netip.AddrPort,
) (net.Conn, probeSocketObservation)

type gatewayHTTPObservationExchange func(
	context.Context,
	net.Conn,
) probeSocketObservation

// allGatewayHTTPObservationCauses requires every terminal cause
// to satisfy the supplied classification policy.
//
// A recognized cause must not conceal an unrelated operational
// failure within a joined error. Traversal is explicitly bounded.
func allGatewayHTTPObservationCauses(
	err error,
	allowed func(error) bool,
) bool {
	if err == nil || allowed == nil {
		return false
	}

	pending := []error{err}
	visited := 0

	for len(pending) > 0 {
		visited++

		if visited > gatewayHTTPObservationCauseLimit {
			return false
		}

		last := len(pending) - 1
		current := pending[last]
		pending = pending[:last]

		if current == nil {
			return false
		}

		// Inspect the immediate node's interface contract.
		// An error-chain search would bypass traversal boundaries.
		switch wrapped := any(current).(type) {
		case interface{ Unwrap() []error }:
			children := wrapped.Unwrap()

			if len(children) == 0 ||
				len(children) > gatewayHTTPObservationCauseLimit-visited-len(pending) {
				return false
			}

			pending = append(pending, children...)

		case interface{ Unwrap() error }:
			child := wrapped.Unwrap()

			if child != nil {
				pending = append(pending, child)
				continue
			}

			if !allowed(current) {
				return false
			}

		default:
			if !allowed(current) {
				return false
			}
		}
	}

	return true
}

// gatewayHTTPObservationTimeout identifies a deadline-related
// terminal cause without accepting arbitrary timeout-like errors.
func gatewayHTTPObservationTimeout(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, os.ErrDeadlineExceeded) ||
		errors.Is(err, syscall.ETIMEDOUT)
}

// gatewayHTTPObservationContextAllowed permits only an absent
// context error or an exclusively deadline-related context error.
//
// Explicit cancellation is never evidence of unavailability.
func gatewayHTTPObservationContextAllowed(err error) bool {
	return err == nil ||
		allGatewayHTTPObservationCauses(err, func(cause error) bool {
			return errors.Is(cause, context.DeadlineExceeded)
		})
}

// gatewayHTTPObservationNetworkCause recognizes a closed set of
// connection-level negative observations.
//
// Local acquisition, permissions and resource failures are
// intentionally excluded.
func gatewayHTTPObservationNetworkCause(err error) bool {
	return gatewayHTTPObservationTimeout(err) ||
		errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.ECONNABORTED) ||
		errors.Is(err, syscall.ENETUNREACH) ||
		errors.Is(err, syscall.EHOSTUNREACH)
}

// gatewayHTTPObservationResponseCause extends network failure
// classification with explicitly recognized exchange failures.
func gatewayHTTPObservationResponseCause(err error) bool {
	return gatewayHTTPObservationNetworkCause(err) ||
		errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, errInvalidHTTPProbe)
}

func gatewayHTTPObservationFailure(
	observation probeSocketObservation,
	status error,
	closeErr error,
) error {
	return errors.Join(
		errGatewayHTTPObservationFailed,
		observation.operationErr,
		observation.contextErr,
		observation.managementErr,
		status,
		closeErr,
	)
}

// classifyGatewayHTTPAcquisitionFailure distinguishes a completed
// negative dial observation from an acquisition management failure.
func classifyGatewayHTTPAcquisitionFailure(
	observation probeSocketObservation,
	status error,
) (GatewayHTTPObservation, error) {
	if observation.attempted &&
		observation.managementErr == nil &&
		gatewayHTTPObservationContextAllowed(observation.contextErr) &&
		gatewayHTTPObservationContextAllowed(status) &&
		allGatewayHTTPObservationCauses(
			observation.operationErr,
			gatewayHTTPObservationNetworkCause,
		) {
		return GatewayHTTPUnavailable, nil
	}

	return 0, gatewayHTTPObservationFailure(
		observation,
		status,
		nil,
	)
}

// classifyGatewayHTTPExchange preserves the distinction between
// the result of an attempted exchange and its operational validity.
func classifyGatewayHTTPExchange(
	observation probeSocketObservation,
	status error,
	closeErr error,
) (GatewayHTTPObservation, error) {
	if !observation.attempted ||
		observation.managementErr != nil ||
		closeErr != nil ||
		!gatewayHTTPObservationContextAllowed(observation.contextErr) ||
		!gatewayHTTPObservationContextAllowed(status) {
		return 0, gatewayHTTPObservationFailure(
			observation,
			status,
			closeErr,
		)
	}

	if observation.operationErr == nil {
		// A completed positive exchange is still subject to the
		// enclosing observation deadline. The caller must reject
		// a positive observation received after its own deadline.
		return GatewayHTTPReachable, nil
	}

	if allGatewayHTTPObservationCauses(
		observation.operationErr,
		gatewayHTTPObservationResponseCause,
	) {
		return GatewayHTTPUnavailable, nil
	}

	return 0, gatewayHTTPObservationFailure(
		observation,
		status,
		closeErr,
	)
}

// acquireNativeGatewayHTTPObservation uses the qualified
// source-bound socket acquisition implementation.
func acquireNativeGatewayHTTPObservation(
	ctx context.Context,
	network string,
	source netip.Addr,
	target netip.AddrPort,
) (net.Conn, probeSocketObservation) {
	return observeProbeSocketDialWith(
		ctx,
		network,
		source,
		target,
		dialProbeNative,
	)
}

// exchangeNativeGatewayHTTPObservation reuses the established
// canonical HTTP request and response validation.
func exchangeNativeGatewayHTTPObservation(
	ctx context.Context,
	conn net.Conn,
) probeSocketObservation {
	return observeProbeSocketIO(
		ctx,
		conn,
		func(socket net.Conn) error {
			if err := writeHTTPProbeRequest(socket); err != nil {
				return err
			}

			return readHTTPProbeResponse(socket)
		},
	)
}

// ObserveGatewayHTTP performs one independently owned gateway
// HTTP observation.
//
// Only explicitly classified connection and HTTP exchange failures
// establish a negative observation. Operational failures are errors.
func ObserveGatewayHTTP(
	ctx context.Context,
	settings GatewayHTTPSettings,
) (GatewayHTTPObservation, error) {
	return observeGatewayHTTPWith(
		ctx,
		settings,
		acquireNativeGatewayHTTPObservation,
		exchangeNativeGatewayHTTPObservation,
	)
}

func observeGatewayHTTPWith(
	ctx context.Context,
	settings GatewayHTTPSettings,
	acquire gatewayHTTPObservationAcquire,
	exchange gatewayHTTPObservationExchange,
) (GatewayHTTPObservation, error) {
	if ctx == nil || !settings.Valid() ||
		acquire == nil || exchange == nil {
		return 0, errInvalidGatewayHTTPObservation
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return 0, errors.Join(errGatewayHTTPObservationFailed, err)
	}

	target := netip.AddrPortFrom(
		settings.Gateway,
		localConnectivityHTTPPort,
	)

	conn, acquisition := acquire(
		ctx,
		"tcp4",
		settings.Source,
		target,
	)

	status := tcpProbeStatus(ctx)

	if conn == nil {
		return classifyGatewayHTTPAcquisitionFailure(
			acquisition,
			status,
		)
	}

	// Any returned connection transfers cleanup responsibility,
	// including an inconsistent partial acquisition.
	if !acquisition.attempted ||
		acquisition.operationErr != nil ||
		acquisition.contextErr != nil ||
		acquisition.managementErr != nil ||
		status != nil {
		return 0, gatewayHTTPObservationFailure(
			acquisition,
			status,
			conn.Close(),
		)
	}

	observed := exchange(ctx, conn)
	closeErr := conn.Close()

	return classifyGatewayHTTPExchange(
		observed,
		tcpProbeStatus(ctx),
		closeErr,
	)
}
