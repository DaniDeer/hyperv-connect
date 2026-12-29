package networkprobe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"reflect"
	"syscall"
	"testing"
	"time"
)

type gatewayHTTPObservationTestFixture struct {
	connection *probeSocketObservationTestConnection
	acquired   net.Conn

	dialResult     probeSocketObservation
	exchangeResult probeSocketObservation

	operations []string
	network    string
	source     netip.Addr
	target     netip.AddrPort

	cancelDial     context.CancelFunc
	cancelExchange context.CancelFunc
}

func newGatewayHTTPObservationTestFixture() *gatewayHTTPObservationTestFixture {
	connection := &probeSocketObservationTestConnection{}

	return &gatewayHTTPObservationTestFixture{
		connection: connection,
		acquired:   connection,
		dialResult: probeSocketObservation{
			attempted: true,
		},
		exchangeResult: probeSocketObservation{
			attempted: true,
		},
	}
}

func gatewayHTTPObservationTestSettings() GatewayHTTPSettings {
	return GatewayHTTPSettings{
		Source:  netip.MustParseAddr("192.0.2.2"),
		Gateway: netip.MustParseAddr("192.0.2.1"),
	}
}

func (fixture *gatewayHTTPObservationTestFixture) acquire(
	_ context.Context,
	network string,
	source netip.Addr,
	target netip.AddrPort,
) (net.Conn, probeSocketObservation) {
	fixture.operations = append(fixture.operations, "acquire")

	fixture.network = network
	fixture.source = source
	fixture.target = target

	if fixture.cancelDial != nil {
		fixture.cancelDial()
	}

	return fixture.acquired, fixture.dialResult
}

func (fixture *gatewayHTTPObservationTestFixture) exchange(
	_ context.Context,
	conn net.Conn,
) probeSocketObservation {
	fixture.operations = append(fixture.operations, "exchange")

	if conn != fixture.connection {
		return probeSocketObservation{
			managementErr: errors.New("unexpected fixture connection"),
		}
	}

	if fixture.cancelExchange != nil {
		fixture.cancelExchange()
	}

	return fixture.exchangeResult
}

func verifyGatewayHTTPObservationOperations(
	t *testing.T,
	fixture *gatewayHTTPObservationTestFixture,
	expectedCloses int,
	expected ...string,
) {
	t.Helper()

	if !reflect.DeepEqual(fixture.operations, expected) {
		t.Fatalf("operations: got %v, want %v",
			fixture.operations, expected)
	}

	_, closes := fixture.connection.observations()

	if closes != expectedCloses {
		t.Fatalf("socket closes: got %d, want %d",
			closes, expectedCloses)
	}
}

func TestGatewayHTTPObservationContract(t *testing.T) {
	if GatewayHTTPReachable == 0 ||
		GatewayHTTPUnavailable == 0 ||
		GatewayHTTPReachable == GatewayHTTPUnavailable {
		t.Fatal("gateway observation states are not independent")
	}
}

func TestGatewayHTTPObservationBindingReachable(t *testing.T) {
	fixture := newGatewayHTTPObservationTestFixture()
	settings := gatewayHTTPObservationTestSettings()

	state, err := observeGatewayHTTPWith(
		t.Context(),
		settings,
		fixture.acquire,
		fixture.exchange,
	)

	if state != GatewayHTTPReachable || err != nil {
		t.Fatalf("reachable gateway: state=%v err=%v", state, err)
	}

	if fixture.network != "tcp4" ||
		fixture.source != settings.Source ||
		fixture.target != netip.AddrPortFrom(
			settings.Gateway,
			8080,
		) {
		t.Fatalf("gateway binding: network=%s source=%v target=%v",
			fixture.network, fixture.source, fixture.target)
	}

	verifyGatewayHTTPObservationOperations(
		t, fixture, 1, "acquire", "exchange",
	)
}

func TestGatewayHTTPObservationDialRefusal(t *testing.T) {
	fixture := newGatewayHTTPObservationTestFixture()

	fixture.acquired = nil
	fixture.dialResult.operationErr = &net.OpError{
		Op:  "dial",
		Net: "tcp4",
		Err: syscall.ECONNREFUSED,
	}

	state, err := observeGatewayHTTPWith(
		t.Context(),
		gatewayHTTPObservationTestSettings(),
		fixture.acquire,
		fixture.exchange,
	)

	if state != GatewayHTTPUnavailable || err != nil {
		t.Fatalf("refused gateway: state=%v err=%v", state, err)
	}

	verifyGatewayHTTPObservationOperations(
		t, fixture, 0, "acquire",
	)
}

func TestGatewayHTTPObservationExchangeFailures(t *testing.T) {
	unknown := errors.New("unclassified HTTP operation failure")

	tests := []struct {
		name        string
		cause       error
		contextErr  error
		unavailable bool
	}{
		{
			name:        "response-mismatch",
			cause:       errInvalidHTTPProbe,
			unavailable: true,
		},
		{
			name:        "remote-eof",
			cause:       io.EOF,
			unavailable: true,
		},
		{
			name: "incomplete-http-response",
			cause: errors.Join(
				errInvalidHTTPProbe,
				io.ErrUnexpectedEOF,
			),
			unavailable: true,
		},
		{
			name:        "connection-reset",
			cause:       syscall.ECONNRESET,
			unavailable: true,
		},
		{
			name:        "network-timeout",
			cause:       os.ErrDeadlineExceeded,
			contextErr:  context.DeadlineExceeded,
			unavailable: true,
		},
		{
			name:        "wrapped-timeout",
			cause:       fmt.Errorf("read failed: %w", syscall.ETIMEDOUT),
			unavailable: true,
		},
		{
			name:  "unknown-failure",
			cause: unknown,
		},
		{
			name: "mixed-response-and-unknown-error",
			cause: errors.Join(
				errInvalidHTTPProbe,
				unknown,
			),
		},
		{
			name: "mixed-remote-and-local-error",
			cause: errors.Join(
				syscall.ECONNRESET,
				syscall.EBADF,
			),
		},
		{
			name: "mixed-timeout-and-local-error",
			cause: errors.Join(
				os.ErrDeadlineExceeded,
				syscall.EIO,
			),
			contextErr: context.DeadlineExceeded,
		},
		{
			name:  "local-short-write",
			cause: io.ErrShortWrite,
		},
		{
			name:       "cancelled-exchange",
			cause:      io.EOF,
			contextErr: context.Canceled,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newGatewayHTTPObservationTestFixture()

			fixture.exchangeResult.operationErr = test.cause
			fixture.exchangeResult.contextErr = test.contextErr

			state, err := observeGatewayHTTPWith(
				t.Context(),
				gatewayHTTPObservationTestSettings(),
				fixture.acquire,
				fixture.exchange,
			)

			if test.unavailable {
				if state != GatewayHTTPUnavailable || err != nil {
					t.Fatalf("negative observation: state=%v err=%v",
						state, err)
				}
			} else {
				if state != 0 ||
					!errors.Is(err, errGatewayHTTPObservationFailed) ||
					!errors.Is(err, test.cause) {
					t.Fatalf("operational failure: state=%v err=%v",
						state, err)
				}

				if test.contextErr != nil &&
					!errors.Is(err, test.contextErr) {
					t.Fatalf("missing context failure: %v", err)
				}
			}

			verifyGatewayHTTPObservationOperations(
				t, fixture, 1, "acquire", "exchange",
			)
		})
	}
}

func TestGatewayHTTPObservationDialFailures(t *testing.T) {
	unknown := errors.New("unknown dial operation failure")

	tests := []struct {
		name        string
		cause       error
		contextErr  error
		attempted   bool
		unavailable bool
	}{
		{
			name:        "remote-refusal",
			cause:       syscall.ECONNREFUSED,
			attempted:   true,
			unavailable: true,
		},
		{
			name:        "network-unreachable",
			cause:       syscall.ENETUNREACH,
			attempted:   true,
			unavailable: true,
		},
		{
			name:        "host-unreachable",
			cause:       syscall.EHOSTUNREACH,
			attempted:   true,
			unavailable: true,
		},
		{
			name:        "dial-timeout",
			cause:       syscall.ETIMEDOUT,
			contextErr:  context.DeadlineExceeded,
			attempted:   true,
			unavailable: true,
		},
		{
			name:      "source-address-unavailable",
			cause:     syscall.EADDRNOTAVAIL,
			attempted: true,
		},
		{
			name:      "resource-exhaustion",
			cause:     syscall.EMFILE,
			attempted: true,
		},
		{
			name:      "permission-denied",
			cause:     syscall.EACCES,
			attempted: true,
		},
		{
			name:      "unknown-dial-error",
			cause:     unknown,
			attempted: true,
		},
		{
			name:      "http-error-during-dial",
			cause:     errInvalidHTTPProbe,
			attempted: true,
		},
		{
			name: "mixed-refusal-and-local-error",
			cause: errors.Join(
				syscall.ECONNREFUSED,
				syscall.EMFILE,
			),
			attempted: true,
		},
		{
			name:       "deadline-without-attempt",
			contextErr: context.DeadlineExceeded,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newGatewayHTTPObservationTestFixture()

			fixture.acquired = nil
			fixture.dialResult = probeSocketObservation{
				attempted:    test.attempted,
				operationErr: test.cause,
				contextErr:   test.contextErr,
			}

			state, err := observeGatewayHTTPWith(
				t.Context(),
				gatewayHTTPObservationTestSettings(),
				fixture.acquire,
				fixture.exchange,
			)

			if test.unavailable {
				if state != GatewayHTTPUnavailable || err != nil {
					t.Fatalf("dial observation: state=%v err=%v",
						state, err)
				}
			} else {
				if state != 0 ||
					!errors.Is(
						err,
						errGatewayHTTPObservationFailed,
					) {
					t.Fatalf("dial failure: state=%v err=%v",
						state, err)
				}

				if test.cause != nil &&
					!errors.Is(err, test.cause) {
					t.Fatalf("dial cause lost: %v", err)
				}

				if test.contextErr != nil &&
					!errors.Is(err, test.contextErr) {
					t.Fatalf("dial context failure lost: %v", err)
				}
			}

			verifyGatewayHTTPObservationOperations(
				t, fixture, 0, "acquire",
			)
		})
	}
}

func TestGatewayHTTPObservationManagementFailure(t *testing.T) {
	failure := errors.New("temporary socket deadline reset failed")

	fixture := newGatewayHTTPObservationTestFixture()

	fixture.exchangeResult.operationErr = syscall.ECONNRESET
	fixture.exchangeResult.managementErr = failure

	state, err := observeGatewayHTTPWith(
		t.Context(),
		gatewayHTTPObservationTestSettings(),
		fixture.acquire,
		fixture.exchange,
	)

	if state != 0 ||
		!errors.Is(err, errGatewayHTTPObservationFailed) ||
		!errors.Is(err, syscall.ECONNRESET) ||
		!errors.Is(err, failure) {
		t.Fatalf("management failure: state=%v err=%v", state, err)
	}

	verifyGatewayHTTPObservationOperations(
		t, fixture, 1, "acquire", "exchange",
	)
}

func TestGatewayHTTPObservationCloseFailures(t *testing.T) {
	closeFailure := errors.New("gateway connection close failed")

	tests := []struct {
		name  string
		cause error
	}{
		{
			name: "successful-exchange",
		},
		{
			name:  "negative-exchange",
			cause: syscall.ECONNRESET,
		},
		{
			name:  "unknown-exchange-failure",
			cause: errors.New("unknown exchange failure"),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newGatewayHTTPObservationTestFixture()

			fixture.connection.closeErr = closeFailure
			fixture.exchangeResult.operationErr = test.cause

			state, err := observeGatewayHTTPWith(
				t.Context(),
				gatewayHTTPObservationTestSettings(),
				fixture.acquire,
				fixture.exchange,
			)

			if state != 0 ||
				!errors.Is(
					err,
					errGatewayHTTPObservationFailed,
				) ||
				!errors.Is(err, closeFailure) {
				t.Fatalf("close failure: state=%v err=%v",
					state, err)
			}

			if test.cause != nil && !errors.Is(err, test.cause) {
				t.Fatalf("exchange failure lost during close: %v",
					err)
			}

			verifyGatewayHTTPObservationOperations(
				t, fixture, 1, "acquire", "exchange",
			)
		})
	}
}

func TestGatewayHTTPObservationInconsistentAcquisition(t *testing.T) {
	t.Run("missing-connection", func(t *testing.T) {
		fixture := newGatewayHTTPObservationTestFixture()
		fixture.acquired = nil

		state, err := observeGatewayHTTPWith(
			t.Context(),
			gatewayHTTPObservationTestSettings(),
			fixture.acquire,
			fixture.exchange,
		)

		if state != 0 ||
			!errors.Is(err, errGatewayHTTPObservationFailed) {
			t.Fatalf("missing connection: state=%v err=%v",
				state, err)
		}

		verifyGatewayHTTPObservationOperations(
			t, fixture, 0, "acquire",
		)
	})

	t.Run("connection-and-failure", func(t *testing.T) {
		fixture := newGatewayHTTPObservationTestFixture()

		fixture.dialResult.operationErr = syscall.ECONNREFUSED

		state, err := observeGatewayHTTPWith(
			t.Context(),
			gatewayHTTPObservationTestSettings(),
			fixture.acquire,
			fixture.exchange,
		)

		if state != 0 ||
			!errors.Is(err, errGatewayHTTPObservationFailed) ||
			!errors.Is(err, syscall.ECONNREFUSED) {
			t.Fatalf("inconsistent acquisition: state=%v err=%v",
				state, err)
		}

		verifyGatewayHTTPObservationOperations(
			t, fixture, 1, "acquire",
		)
	})
}

func TestGatewayHTTPObservationCancellation(t *testing.T) {
	t.Run("during-acquisition", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		fixture := newGatewayHTTPObservationTestFixture()
		fixture.cancelDial = cancel

		state, err := observeGatewayHTTPWith(
			ctx,
			gatewayHTTPObservationTestSettings(),
			fixture.acquire,
			fixture.exchange,
		)

		if state != 0 ||
			!errors.Is(err, errGatewayHTTPObservationFailed) ||
			!errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled acquisition: state=%v err=%v",
				state, err)
		}

		verifyGatewayHTTPObservationOperations(
			t, fixture, 1, "acquire",
		)
	})

	t.Run("during-exchange", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		fixture := newGatewayHTTPObservationTestFixture()

		fixture.cancelExchange = cancel
		fixture.exchangeResult.operationErr = syscall.ECONNRESET

		state, err := observeGatewayHTTPWith(
			ctx,
			gatewayHTTPObservationTestSettings(),
			fixture.acquire,
			fixture.exchange,
		)

		if state != 0 ||
			!errors.Is(err, errGatewayHTTPObservationFailed) ||
			!errors.Is(err, context.Canceled) ||
			!errors.Is(err, syscall.ECONNRESET) {
			t.Fatalf("cancelled exchange: state=%v err=%v",
				state, err)
		}

		verifyGatewayHTTPObservationOperations(
			t, fixture, 1, "acquire", "exchange",
		)
	})
}

func TestGatewayHTTPObservationExpiredBeforeStart(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	fixture := newGatewayHTTPObservationTestFixture()

	state, err := observeGatewayHTTPWith(
		ctx,
		gatewayHTTPObservationTestSettings(),
		fixture.acquire,
		fixture.exchange,
	)

	if state != 0 ||
		!errors.Is(err, errGatewayHTTPObservationFailed) ||
		!errors.Is(err, context.DeadlineExceeded) ||
		len(fixture.operations) != 0 {
		t.Fatalf("expired observation: state=%v err=%v operations=%v",
			state, err, fixture.operations)
	}
}

func TestGatewayHTTPObservationLatePositiveResponse(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		50*time.Millisecond,
	)
	defer cancel()

	fixture := newGatewayHTTPObservationTestFixture()

	exchange := func(
		execution context.Context,
		conn net.Conn,
	) probeSocketObservation {
		result := fixture.exchange(execution, conn)

		<-execution.Done()

		result.contextErr = execution.Err()

		return result
	}

	state, err := observeGatewayHTTPWith(
		ctx,
		gatewayHTTPObservationTestSettings(),
		fixture.acquire,
		exchange,
	)

	// A completed canonical response is not a negative observation
	// merely because it arrived too late. Its timeliness remains
	// subject to the caller's observation deadline.
	if state != GatewayHTTPReachable || err != nil ||
		!errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("late positive response: state=%v err=%v context=%v",
			state, err, ctx.Err())
	}

	verifyGatewayHTTPObservationOperations(
		t, fixture, 1, "acquire", "exchange",
	)
}

func TestGatewayHTTPObservationNativeCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	state, err := ObserveGatewayHTTP(
		ctx,
		gatewayHTTPObservationTestSettings(),
	)

	if state != 0 ||
		!errors.Is(err, errGatewayHTTPObservationFailed) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled native observation: state=%v err=%v",
			state, err)
	}
}

func TestGatewayHTTPObservationInvalidDependencies(t *testing.T) {
	fixture := newGatewayHTTPObservationTestFixture()
	settings := gatewayHTTPObservationTestSettings()

	var missing context.Context

	tests := []struct {
		name     string
		ctx      context.Context
		settings GatewayHTTPSettings
		acquire  gatewayHTTPObservationAcquire
		exchange gatewayHTTPObservationExchange
	}{
		{
			"missing-context",
			missing,
			settings,
			fixture.acquire,
			fixture.exchange,
		},
		{
			"invalid-settings",
			t.Context(),
			GatewayHTTPSettings{},
			fixture.acquire,
			fixture.exchange,
		},
		{
			"missing-acquisition",
			t.Context(),
			settings,
			nil,
			fixture.exchange,
		},
		{
			"missing-exchange",
			t.Context(),
			settings,
			fixture.acquire,
			nil,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state, err := observeGatewayHTTPWith(
				test.ctx,
				test.settings,
				test.acquire,
				test.exchange,
			)

			if state != 0 ||
				!errors.Is(
					err,
					errInvalidGatewayHTTPObservation,
				) ||
				len(fixture.operations) != 0 {
				t.Fatalf("invalid contract: state=%v err=%v",
					state, err)
			}
		})
	}
}
