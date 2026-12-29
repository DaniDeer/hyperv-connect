package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"
)

// probeSocketObservation preserves the independent outcomes of an
// attempted socket operation.
//
// Network and I/O errors must remain distinguishable from context
// termination and local resource management failures.
type probeSocketObservation struct {
	attempted     bool
	operationErr  error
	contextErr    error
	managementErr error
}

// legacyDialError preserves the established acquisition error
// precedence while exposing local management failures.
func (observation probeSocketObservation) legacyDialError() error {
	if observation.contextErr != nil {
		if observation.managementErr == nil {
			return observation.contextErr
		}

		return errors.Join(
			observation.contextErr,
			observation.managementErr,
		)
	}

	if observation.managementErr != nil {
		if observation.operationErr == nil {
			return observation.managementErr
		}

		return errors.Join(
			observation.operationErr,
			observation.managementErr,
		)
	}

	return observation.operationErr
}

// legacyIOError retains the established context precedence for
// callers that use the combined-error socket operation API.
func (observation probeSocketObservation) legacyIOError() error {
	if !observation.attempted {
		return observation.legacyDialError()
	}

	operationErr := observation.operationErr

	if observation.contextErr != nil {
		operationErr = observation.contextErr
	}

	return errors.Join(
		operationErr,
		observation.managementErr,
	)
}

// observeProbeSocketDialWith owns every acquired connection until
// successful ownership transfer.
//
// Failed or cancelled acquisitions release acquired resources.
// Acquisition, context and cleanup failures remain independent.
func observeProbeSocketDialWith(
	ctx context.Context,
	network string,
	source netip.Addr,
	target netip.AddrPort,
	dial tcpProbeDial,
) (net.Conn, probeSocketObservation) {
	if ctx == nil || dial == nil ||
		!validProbeEndpoint(network, source, target) {
		return nil, probeSocketObservation{
			managementErr: errInvalidProbeSocket,
		}
	}

	bounded, cancel := context.WithTimeout(
		ctx,
		probeSocketTimeout,
	)
	defer cancel()

	deadline, _ := bounded.Deadline()

	if err := probeContextStatus(bounded, deadline); err != nil {
		return nil, probeSocketObservation{
			contextErr: err,
		}
	}

	conn, operationErr := dial(
		bounded,
		network,
		source,
		target,
	)

	result := probeSocketObservation{
		attempted:    true,
		operationErr: operationErr,
		contextErr:   probeContextStatus(bounded, deadline),
	}

	if (conn == nil && operationErr == nil && result.contextErr == nil) ||
		(conn != nil && operationErr != nil) {
		result.managementErr = errInvalidProbeSocket
	}

	if result.operationErr != nil ||
		result.contextErr != nil ||
		result.managementErr != nil {
		if conn != nil {
			result.managementErr = errors.Join(
				result.managementErr,
				conn.Close(),
			)
		}

		if status := probeContextStatus(
			bounded,
			deadline,
		); status != nil {
			result.contextErr = status
		}

		return nil, result
	}

	return conn, result
}

// observeProbeSocketIO coordinates one bounded operation without
// acquiring or releasing ownership of the supplied connection.
//
// Temporary deadline acquisition, interruption and restoration
// failures are local management errors, not network observations.
func observeProbeSocketIO(
	ctx context.Context,
	conn net.Conn,
	operation func(net.Conn) error,
) (result probeSocketObservation) {
	if ctx == nil || conn == nil || operation == nil {
		return probeSocketObservation{
			managementErr: errInvalidProbeSocket,
		}
	}

	bounded, cancel := context.WithTimeout(
		ctx,
		probeSocketTimeout,
	)
	defer cancel()

	deadline, _ := bounded.Deadline()

	if err := probeContextStatus(bounded, deadline); err != nil {
		return probeSocketObservation{
			contextErr: err,
		}
	}

	if err := conn.SetDeadline(deadline); err != nil {
		return probeSocketObservation{
			contextErr:    probeContextStatus(bounded, deadline),
			managementErr: err,
		}
	}

	interrupted := make(chan error, 1)

	stop := context.AfterFunc(bounded, func() {
		interrupted <- conn.SetDeadline(time.Now())
	})

	defer func() {
		var interruptErr error

		// Once cancellation has initiated its deadline update,
		// await that update before restoring the socket deadline.
		if !stop() {
			interruptErr = <-interrupted
		}

		result.managementErr = errors.Join(
			result.managementErr,
			interruptErr,
			conn.SetDeadline(time.Time{}),
		)

		if status := probeContextStatus(
			bounded,
			deadline,
		); status != nil {
			result.contextErr = status
		}
	}()

	if err := probeContextStatus(bounded, deadline); err != nil {
		result.contextErr = err

		return result
	}

	result.attempted = true
	result.operationErr = operation(conn)

	return result
}
