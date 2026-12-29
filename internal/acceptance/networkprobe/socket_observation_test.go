package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"syscall"
	"testing"
	"time"
)

type probeSocketObservationTestConnection struct {
	net.Conn

	mutex          sync.Mutex
	deadlines      []time.Time
	closeCalls     int
	setupErr       error
	interruptErr   error
	resetErr       error
	closeErr       error
	interruptReady chan struct{}
}

func (conn *probeSocketObservationTestConnection) SetDeadline(
	deadline time.Time,
) error {
	conn.mutex.Lock()
	defer conn.mutex.Unlock()

	conn.deadlines = append(conn.deadlines, deadline)

	switch {
	case deadline.IsZero():
		return conn.resetErr
	case len(conn.deadlines) == 1:
		return conn.setupErr
	default:
		if conn.interruptReady != nil {
			close(conn.interruptReady)
			conn.interruptReady = nil
		}

		return conn.interruptErr
	}
}

func (conn *probeSocketObservationTestConnection) Close() error {
	conn.mutex.Lock()
	defer conn.mutex.Unlock()

	conn.closeCalls++

	return conn.closeErr
}

func (conn *probeSocketObservationTestConnection) observations() (
	[]time.Time,
	int,
) {
	conn.mutex.Lock()
	defer conn.mutex.Unlock()

	return append([]time.Time(nil), conn.deadlines...), conn.closeCalls
}

func probeSocketObservationTestEndpoints() (
	netip.Addr,
	netip.AddrPort,
) {
	return netip.MustParseAddr("192.0.2.2"),
		netip.MustParseAddrPort("192.0.2.1:8080")
}

func verifyProbeSocketObservation(
	t *testing.T,
	actual probeSocketObservation,
	attempted bool,
	operationErr error,
	contextErr error,
	managementErr error,
) {
	t.Helper()

	if actual.attempted != attempted ||
		!errors.Is(actual.operationErr, operationErr) ||
		!errors.Is(actual.contextErr, contextErr) ||
		!errors.Is(actual.managementErr, managementErr) {
		t.Fatalf(
			"observation: attempted=%t operation=%v context=%v management=%v",
			actual.attempted,
			actual.operationErr,
			actual.contextErr,
			actual.managementErr,
		)
	}
}

func TestProbeSocketObservationDialSuccess(t *testing.T) {
	source, target := probeSocketObservationTestEndpoints()
	connection := &probeSocketObservationTestConnection{}

	calls := 0

	owned, result := observeProbeSocketDialWith(
		t.Context(),
		"tcp4",
		source,
		target,
		func(
			ctx context.Context,
			network string,
			actualSource netip.Addr,
			actualTarget netip.AddrPort,
		) (net.Conn, error) {
			calls++

			if network != "tcp4" ||
				actualSource != source ||
				actualTarget != target {
				t.Fatal("socket acquisition parameters changed")
			}

			deadline, ok := ctx.Deadline()
			if !ok ||
				time.Until(deadline) <= 0 ||
				time.Until(deadline) > probeSocketTimeout {
				t.Fatal("socket acquisition was not bounded")
			}

			return connection, nil
		},
	)

	verifyProbeSocketObservation(
		t, result, true, nil, nil, nil,
	)

	_, closes := connection.observations()

	if owned != connection || calls != 1 || closes != 0 {
		t.Fatalf("ownership: connection=%v calls=%d closes=%d",
			owned, calls, closes)
	}

	if err := owned.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestProbeSocketObservationDialFailure(t *testing.T) {
	source, target := probeSocketObservationTestEndpoints()

	owned, result := observeProbeSocketDialWith(
		t.Context(),
		"tcp4",
		source,
		target,
		func(
			context.Context,
			string,
			netip.Addr,
			netip.AddrPort,
		) (net.Conn, error) {
			return nil, syscall.ECONNREFUSED
		},
	)

	verifyProbeSocketObservation(
		t, result, true, syscall.ECONNREFUSED, nil, nil,
	)

	if owned != nil {
		t.Fatal("failed acquisition transferred ownership")
	}
}

func TestProbeSocketObservationDialMissingConnection(t *testing.T) {
	source, target := probeSocketObservationTestEndpoints()

	owned, result := observeProbeSocketDialWith(
		t.Context(),
		"tcp4",
		source,
		target,
		func(
			context.Context,
			string,
			netip.Addr,
			netip.AddrPort,
		) (net.Conn, error) {
			return nil, nil
		},
	)

	verifyProbeSocketObservation(
		t, result, true, nil, nil, errInvalidProbeSocket,
	)

	if owned != nil {
		t.Fatal("inconsistent acquisition transferred ownership")
	}
}

func TestProbeSocketObservationDialInconsistentAcquisition(t *testing.T) {
	source, target := probeSocketObservationTestEndpoints()

	closeFailure := errors.New("acquired socket close failed")

	connection := &probeSocketObservationTestConnection{
		closeErr: closeFailure,
	}

	owned, result := observeProbeSocketDialWith(
		t.Context(),
		"tcp4",
		source,
		target,
		func(
			context.Context,
			string,
			netip.Addr,
			netip.AddrPort,
		) (net.Conn, error) {
			return connection, syscall.ECONNREFUSED
		},
	)

	verifyProbeSocketObservation(
		t,
		result,
		true,
		syscall.ECONNREFUSED,
		nil,
		errInvalidProbeSocket,
	)

	_, closes := connection.observations()

	if owned != nil || closes != 1 ||
		!errors.Is(result.managementErr, closeFailure) {
		t.Fatalf("inconsistent acquisition: owned=%v closes=%d management=%v",
			owned, closes, result.managementErr)
	}
}

func TestProbeSocketObservationDialCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	source, target := probeSocketObservationTestEndpoints()

	operationFailure := errors.New("dial operation failed")
	closeFailure := errors.New("dial cleanup failed")

	connection := &probeSocketObservationTestConnection{
		closeErr: closeFailure,
	}

	owned, result := observeProbeSocketDialWith(
		ctx,
		"tcp4",
		source,
		target,
		func(
			context.Context,
			string,
			netip.Addr,
			netip.AddrPort,
		) (net.Conn, error) {
			cancel()

			return connection, operationFailure
		},
	)

	verifyProbeSocketObservation(
		t,
		result,
		true,
		operationFailure,
		context.Canceled,
		closeFailure,
	)

	_, closes := connection.observations()

	if owned != nil || closes != 1 {
		t.Fatalf("cancelled acquisition: owned=%v closes=%d",
			owned, closes)
	}
}

func TestProbeSocketObservationDialCancelledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	source, target := probeSocketObservationTestEndpoints()

	owned, result := observeProbeSocketDialWith(
		ctx,
		"tcp4",
		source,
		target,
		func(
			context.Context,
			string,
			netip.Addr,
			netip.AddrPort,
		) (net.Conn, error) {
			t.Fatal("cancelled acquisition invoked dial")

			return nil, nil
		},
	)

	verifyProbeSocketObservation(
		t, result, false, nil, context.Canceled, nil,
	)

	if owned != nil {
		t.Fatal("cancelled acquisition transferred ownership")
	}
}

func TestProbeSocketObservationDialInvalidDependencies(t *testing.T) {
	source, target := probeSocketObservationTestEndpoints()

	owned, result := observeProbeSocketDialWith(
		t.Context(),
		"tcp4",
		source,
		target,
		nil,
	)

	verifyProbeSocketObservation(
		t, result, false, nil, nil, errInvalidProbeSocket,
	)

	if owned != nil {
		t.Fatal("invalid acquisition transferred ownership")
	}
}

func TestProbeSocketObservationIOSuccess(t *testing.T) {
	connection := &probeSocketObservationTestConnection{}

	calls := 0

	result := observeProbeSocketIO(
		t.Context(),
		connection,
		func(socket net.Conn) error {
			calls++

			if socket != connection {
				t.Fatal("operation received a different socket")
			}

			return nil
		},
	)

	verifyProbeSocketObservation(
		t, result, true, nil, nil, nil,
	)

	deadlines, closes := connection.observations()

	if calls != 1 || closes != 0 ||
		len(deadlines) != 2 ||
		deadlines[0].IsZero() ||
		!deadlines[1].IsZero() {
		t.Fatalf("I/O ownership: calls=%d closes=%d deadlines=%v",
			calls, closes, deadlines)
	}
}

func TestProbeSocketObservationIOOperationFailure(t *testing.T) {
	connection := &probeSocketObservationTestConnection{}

	failure := errors.New("socket exchange failed")

	result := observeProbeSocketIO(
		t.Context(),
		connection,
		func(net.Conn) error {
			return failure
		},
	)

	verifyProbeSocketObservation(
		t, result, true, failure, nil, nil,
	)

	deadlines, closes := connection.observations()

	if closes != 0 || len(deadlines) != 2 ||
		!deadlines[1].IsZero() {
		t.Fatal("failed I/O did not restore its deadline")
	}
}

func TestProbeSocketObservationIOSetupFailure(t *testing.T) {
	failure := errors.New("deadline acquisition failed")

	connection := &probeSocketObservationTestConnection{
		setupErr: failure,
	}

	result := observeProbeSocketIO(
		t.Context(),
		connection,
		func(net.Conn) error {
			t.Fatal("operation ran without its deadline")

			return nil
		},
	)

	verifyProbeSocketObservation(
		t, result, false, nil, nil, failure,
	)

	deadlines, closes := connection.observations()

	if len(deadlines) != 1 || closes != 0 {
		t.Fatalf("failed deadline setup: deadlines=%v closes=%d",
			deadlines, closes)
	}
}

func TestProbeSocketObservationIOResetFailure(t *testing.T) {
	operationFailure := errors.New("HTTP exchange failed")
	resetFailure := errors.New("deadline restoration failed")

	connection := &probeSocketObservationTestConnection{
		resetErr: resetFailure,
	}

	result := observeProbeSocketIO(
		t.Context(),
		connection,
		func(net.Conn) error {
			return operationFailure
		},
	)

	verifyProbeSocketObservation(
		t, result, true, operationFailure, nil, resetFailure,
	)

	deadlines, closes := connection.observations()

	if len(deadlines) != 2 || closes != 0 {
		t.Fatal("unexpected socket management after reset failure")
	}

	if errors.Is(result.operationErr, resetFailure) ||
		errors.Is(result.managementErr, operationFailure) {
		t.Fatal("operation and management failures were mixed")
	}
}

func TestProbeSocketObservationIOCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	operationFailure := errors.New("interrupted exchange failed")
	resetFailure := errors.New("cancelled deadline reset failed")

	connection := &probeSocketObservationTestConnection{
		resetErr: resetFailure,
	}

	result := observeProbeSocketIO(
		ctx,
		connection,
		func(net.Conn) error {
			cancel()

			return operationFailure
		},
	)

	verifyProbeSocketObservation(
		t,
		result,
		true,
		operationFailure,
		context.Canceled,
		resetFailure,
	)

	deadlines, closes := connection.observations()

	if closes != 0 || len(deadlines) < 2 ||
		!deadlines[len(deadlines)-1].IsZero() {
		t.Fatalf("cancelled I/O: closes=%d deadlines=%v",
			closes, deadlines)
	}
}

func TestProbeSocketObservationIOInterruptedDeadlineFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	interruptFailure := errors.New("deadline interruption failed")
	resetFailure := errors.New("deadline reset failed")
	operationFailure := errors.New("interrupted operation failed")

	interrupted := make(chan struct{})

	connection := &probeSocketObservationTestConnection{
		interruptErr:   interruptFailure,
		resetErr:       resetFailure,
		interruptReady: interrupted,
	}

	result := observeProbeSocketIO(
		ctx,
		connection,
		func(net.Conn) error {
			cancel()

			select {
			case <-interrupted:
			case <-time.After(5 * time.Second):
				t.Error("deadline interruption did not occur")
			}

			return operationFailure
		},
	)

	verifyProbeSocketObservation(
		t,
		result,
		true,
		operationFailure,
		context.Canceled,
		interruptFailure,
	)

	deadlines, closes := connection.observations()

	if !errors.Is(result.managementErr, resetFailure) ||
		len(deadlines) != 3 ||
		!deadlines[2].IsZero() ||
		closes != 0 {
		t.Fatalf("interruption cleanup: management=%v deadlines=%v closes=%d",
			result.managementErr, deadlines, closes)
	}
}

func TestProbeSocketObservationIOCancelledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	connection := &probeSocketObservationTestConnection{}

	result := observeProbeSocketIO(
		ctx,
		connection,
		func(net.Conn) error {
			t.Fatal("cancelled I/O invoked operation")

			return nil
		},
	)

	verifyProbeSocketObservation(
		t, result, false, nil, context.Canceled, nil,
	)

	deadlines, closes := connection.observations()

	if len(deadlines) != 0 || closes != 0 {
		t.Fatal("cancelled I/O changed socket state")
	}
}

func TestProbeSocketObservationIOInvalidDependencies(t *testing.T) {
	connection := &probeSocketObservationTestConnection{}

	result := observeProbeSocketIO(
		t.Context(),
		connection,
		nil,
	)

	verifyProbeSocketObservation(
		t, result, false, nil, nil, errInvalidProbeSocket,
	)

	deadlines, closes := connection.observations()

	if len(deadlines) != 0 || closes != 0 {
		t.Fatal("invalid I/O changed socket state")
	}
}
