package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestProbeSocketObservationDialExpiredBeforeStart(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	source, target := probeSocketObservationTestEndpoints()

	conn, result := observeProbeSocketDialWith(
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
			t.Fatal("expired acquisition invoked native dial")

			return nil, nil
		},
	)

	verifyProbeSocketObservation(
		t,
		result,
		false,
		nil,
		context.DeadlineExceeded,
		nil,
	)

	if conn != nil {
		t.Fatal("expired acquisition transferred ownership")
	}
}

func TestProbeSocketObservationDialSuccessfulCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	source, target := probeSocketObservationTestEndpoints()

	connection := &probeSocketObservationTestConnection{}

	conn, result := observeProbeSocketDialWith(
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

			return connection, nil
		},
	)

	verifyProbeSocketObservation(
		t,
		result,
		true,
		nil,
		context.Canceled,
		nil,
	)

	_, closes := connection.observations()

	if conn != nil || closes != 1 {
		t.Fatalf("cancelled successful acquisition: owned=%v closes=%d",
			conn, closes)
	}
}

func TestProbeSocketObservationDialParentDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	source, target := probeSocketObservationTestEndpoints()

	connection := &probeSocketObservationTestConnection{}

	var executionContext context.Context

	conn, result := observeProbeSocketDialWith(
		ctx,
		"tcp4",
		source,
		target,
		func(
			execution context.Context,
			_ string,
			_ netip.Addr,
			_ netip.AddrPort,
		) (net.Conn, error) {
			executionContext = execution

			parentDeadline, parentOK := ctx.Deadline()
			actualDeadline, actualOK := execution.Deadline()

			if !parentOK || !actualOK ||
				!actualDeadline.Equal(parentDeadline) {
				t.Fatal("acquisition changed earlier parent deadline")
			}

			return connection, nil
		},
	)

	verifyProbeSocketObservation(t, result, true, nil, nil, nil)

	if conn != connection || executionContext == nil {
		t.Fatal("successful acquisition did not transfer ownership")
	}

	if !errors.Is(executionContext.Err(), context.Canceled) {
		t.Fatal("completed acquisition retained its child context")
	}

	if ctx.Err() != nil {
		t.Fatalf("acquisition cancelled its caller: %v", ctx.Err())
	}

	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestProbeSocketObservationIOExpiredBeforeStart(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	connection := &probeSocketObservationTestConnection{}

	result := observeProbeSocketIO(
		ctx,
		connection,
		func(net.Conn) error {
			t.Fatal("expired I/O invoked operation")

			return nil
		},
	)

	verifyProbeSocketObservation(
		t,
		result,
		false,
		nil,
		context.DeadlineExceeded,
		nil,
	)

	deadlines, closes := connection.observations()

	if len(deadlines) != 0 || closes != 0 {
		t.Fatal("expired operation changed socket state")
	}
}

func TestProbeSocketObservationIONativeDeadline(t *testing.T) {
	connection, _ := probeSocketTestPipe(t)

	ctx, cancel := context.WithTimeout(
		t.Context(),
		50*time.Millisecond,
	)
	defer cancel()

	result := observeProbeSocketIO(
		ctx,
		connection,
		func(socket net.Conn) error {
			var buffer [1]byte

			_, err := socket.Read(buffer[:])

			return err
		},
	)

	if !result.attempted ||
		!errors.Is(result.contextErr, context.DeadlineExceeded) ||
		result.operationErr == nil ||
		result.managementErr != nil {
		t.Fatalf(
			"native deadline: attempted=%t operation=%v context=%v management=%v",
			result.attempted,
			result.operationErr,
			result.contextErr,
			result.managementErr,
		)
	}

	var networkErr net.Error

	if !errors.As(result.operationErr, &networkErr) ||
		!networkErr.Timeout() {
		t.Fatalf("original socket timeout not preserved: %v",
			result.operationErr)
	}
}

func TestProbeSocketObservationNativeTCP(t *testing.T) {
	var configuration net.ListenConfig

	listener, err := configuration.Listen(
		t.Context(),
		"tcp4",
		"127.0.0.1:0",
	)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, listener)

	target := netip.MustParseAddrPort(listener.Addr().String())
	source := netip.MustParseAddr("127.0.0.1")

	conn, result := observeProbeSocketDialWith(
		t.Context(),
		"tcp4",
		source,
		target,
		dialProbeNative,
	)

	verifyProbeSocketObservation(t, result, true, nil, nil, nil)

	if conn == nil {
		t.Fatal("native acquisition returned no connection")
	}

	closeProbeTestResource(t, conn)

	local := netip.MustParseAddrPort(conn.LocalAddr().String())
	remote := netip.MustParseAddrPort(conn.RemoteAddr().String())

	if local.Addr() != source ||
		local.Port() == 0 ||
		remote != target {
		t.Fatalf("native socket identity: local=%v remote=%v",
			local, remote)
	}

	t.Log("Native source-bound TCP acquisition verified")
}

func TestProbeSocketObservationLegacyIOPrecedence(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	operationFailure := errors.New("legacy operation failed")
	resetFailure := errors.New("legacy deadline reset failed")

	connection := &probeSocketObservationTestConnection{
		resetErr: resetFailure,
	}

	err := runProbeIO(
		ctx,
		connection,
		func(net.Conn) error {
			cancel()

			return operationFailure
		},
	)

	if !errors.Is(err, context.Canceled) ||
		!errors.Is(err, resetFailure) ||
		errors.Is(err, operationFailure) {
		t.Fatalf("legacy I/O error precedence changed: %v", err)
	}
}

func TestProbeSocketObservationLegacyDialPrecedence(t *testing.T) {
	operationFailure := errors.New("legacy acquisition failed")
	closeFailure := errors.New("legacy acquisition cleanup failed")

	result := probeSocketObservation{
		attempted:     true,
		operationErr:  operationFailure,
		contextErr:    context.DeadlineExceeded,
		managementErr: closeFailure,
	}

	err := result.legacyDialError()

	if !errors.Is(err, context.DeadlineExceeded) ||
		!errors.Is(err, closeFailure) ||
		errors.Is(err, operationFailure) {
		t.Fatalf("legacy acquisition precedence changed: %v", err)
	}
}
