package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"
)

var (
	errLocalServiceTestFailure = errors.New("local service operation failed")
	errLocalServiceTestClose   = errors.New("local service close failed")
)

type localServiceTestConn struct {
	net.Conn

	calls    *[]string
	closed   int
	closeErr error
}

func (c *localServiceTestConn) Close() error {
	c.closed++
	*c.calls = append(*c.calls, "close")
	return c.closeErr
}

type localServiceTestFixture struct {
	t           *testing.T
	source      netip.Addr
	target      netip.AddrPort
	conn        *localServiceTestConn
	calls       []string
	acquireErr  error
	exchangeErr error
}

func newLocalServiceTestFixture(t *testing.T) *localServiceTestFixture {
	t.Helper()

	f := &localServiceTestFixture{
		t:      t,
		source: netip.MustParseAddr("192.0.2.2"),
		target: netip.MustParseAddrPort("192.0.2.1:8080"),
	}

	f.conn = &localServiceTestConn{calls: &f.calls}

	return f
}

func (f *localServiceTestFixture) acquire(
	_ context.Context,
	source netip.Addr,
	target netip.AddrPort,
) (net.Conn, error) {
	f.calls = append(f.calls, "acquire")

	if source != f.source || target != f.target {
		f.t.Error("unexpected local service endpoint")
	}

	if f.acquireErr != nil {
		return nil, f.acquireErr
	}

	return f.conn, nil
}

func (f *localServiceTestFixture) exchange(
	_ context.Context,
	conn net.Conn,
) error {
	f.calls = append(f.calls, "exchange")

	if conn != f.conn || f.conn.closed != 0 {
		f.t.Error("unexpected or closed local service socket")
	}

	return f.exchangeErr
}

func (f *localServiceTestFixture) run(ctx context.Context) error {
	return probeLocalHTTPWith(
		ctx, f.source, f.target, f.acquire, f.exchange,
	)
}

func TestLocalServiceProbeHTTPValid(t *testing.T) {
	f := newLocalServiceTestFixture(t)

	if err := f.run(t.Context()); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(f.calls, []string{"acquire", "exchange", "close"}) ||
		f.conn.closed != 1 {
		t.Fatalf("local HTTP lifecycle = %v", f.calls)
	}
}

func TestLocalServiceProbeDNSValid(t *testing.T) {
	f := newLocalServiceTestFixture(t)

	f.target = netip.MustParseAddrPort("192.0.2.1:53")

	expected := netip.MustParseAddr("192.0.2.1")

	err := probeLocalDNSWith(
		t.Context(),
		f.source,
		f.target,
		"gateway.hyperv-connect.test",
		expected,
		f.acquire,
		func(
			ctx context.Context,
			conn net.Conn,
			name string,
			rcode uint8,
			address netip.Addr,
		) error {
			if name != "gateway.hyperv-connect.test" ||
				rcode != 0 ||
				address != expected {
				t.Error("unexpected local DNS expectation")
			}

			return f.exchange(ctx, conn)
		},
	)

	if err != nil ||
		!slices.Equal(f.calls, []string{"acquire", "exchange", "close"}) ||
		f.conn.closed != 1 {
		t.Fatalf("local DNS lifecycle = %v, error = %v", f.calls, err)
	}
}

func TestLocalServiceProbeAcquisitionFailure(t *testing.T) {
	f := newLocalServiceTestFixture(t)
	f.acquireErr = errLocalServiceTestFailure

	err := f.run(t.Context())

	if !errors.Is(err, errLocalServiceTestFailure) ||
		!slices.Equal(f.calls, []string{"acquire"}) ||
		f.conn.closed != 0 {
		t.Fatalf("acquisition failure lifecycle = %v, error = %v", f.calls, err)
	}
}

func TestLocalServiceProbeExchangeFailure(t *testing.T) {
	f := newLocalServiceTestFixture(t)
	f.exchangeErr = errLocalServiceTestFailure

	err := f.run(t.Context())

	if !errors.Is(err, errLocalServiceTestFailure) ||
		f.conn.closed != 1 {
		t.Fatalf("exchange failure lifecycle = %v, error = %v", f.calls, err)
	}
}

func TestLocalServiceProbeCloseFailure(t *testing.T) {
	f := newLocalServiceTestFixture(t)
	f.conn.closeErr = errLocalServiceTestClose

	err := f.run(t.Context())

	if !errors.Is(err, errLocalServiceTestClose) ||
		f.conn.closed != 1 {
		t.Fatalf("close failure lifecycle = %v, error = %v", f.calls, err)
	}
}

func TestLocalServiceProbeCombinedFailure(t *testing.T) {
	f := newLocalServiceTestFixture(t)

	f.exchangeErr = errLocalServiceTestFailure
	f.conn.closeErr = errLocalServiceTestClose

	err := f.run(t.Context())

	if !errors.Is(err, errLocalServiceTestFailure) ||
		!errors.Is(err, errLocalServiceTestClose) ||
		f.conn.closed != 1 {
		t.Fatalf("combined lifecycle failure = %v", err)
	}
}

func TestLocalServiceProbeInconsistentAcquisition(t *testing.T) {
	f := newLocalServiceTestFixture(t)

	err := probeLocalServiceWith(
		t.Context(),
		f.source,
		f.target,
		func(
			context.Context,
			netip.Addr,
			netip.AddrPort,
		) (net.Conn, error) {
			return f.conn, errLocalServiceTestFailure
		},
		f.exchange,
	)

	if !errors.Is(err, errLocalServiceTestFailure) ||
		!slices.Equal(f.calls, []string{"close"}) ||
		f.conn.closed != 1 {
		t.Fatalf("inconsistent acquisition: %v, error = %v", f.calls, err)
	}
}

func TestLocalServiceProbeMissingSocket(t *testing.T) {
	f := newLocalServiceTestFixture(t)

	calls := 0

	err := probeLocalServiceWith(
		t.Context(),
		f.source,
		f.target,
		func(
			context.Context,
			netip.Addr,
			netip.AddrPort,
		) (net.Conn, error) {
			calls++
			return nil, nil
		},
		f.exchange,
	)

	if err == nil || calls != 1 || len(f.calls) != 0 {
		t.Fatalf("missing socket error = %v", err)
	}
}

func TestLocalServiceProbeCancelledBeforeStart(t *testing.T) {
	f := newLocalServiceTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := f.run(ctx)

	if !errors.Is(err, context.Canceled) || len(f.calls) != 0 {
		t.Fatalf("cancelled acquisition error = %v", err)
	}
}

func TestLocalServiceProbeCancellationAfterAcquisition(t *testing.T) {
	f := newLocalServiceTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	err := probeLocalServiceWith(
		ctx,
		f.source,
		f.target,
		func(
			context.Context,
			netip.Addr,
			netip.AddrPort,
		) (net.Conn, error) {
			cancel()
			return f.conn, nil
		},
		f.exchange,
	)

	if !errors.Is(err, context.Canceled) ||
		!slices.Equal(f.calls, []string{"close"}) {
		t.Fatalf("cancelled acquired socket: %v, error = %v", f.calls, err)
	}
}

func TestLocalServiceProbeCancellationAfterExchange(t *testing.T) {
	f := newLocalServiceTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	err := probeLocalServiceWith(
		ctx,
		f.source,
		f.target,
		f.acquire,
		func(context.Context, net.Conn) error {
			cancel()
			return nil
		},
	)

	if !errors.Is(err, context.Canceled) || f.conn.closed != 1 {
		t.Fatalf("late cancellation error = %v", err)
	}
}

func TestLocalServiceProbeInvalidDNSExpectation(t *testing.T) {
	f := newLocalServiceTestFixture(t)

	err := probeLocalDNSWith(
		t.Context(),
		f.source,
		f.target,
		"invalid name",
		netip.Addr{},
		f.acquire,
		func(
			context.Context,
			net.Conn,
			string,
			uint8,
			netip.Addr,
		) error {
			t.Error("invalid DNS expectation permitted exchange")
			return nil
		},
	)

	if !errors.Is(err, errInvalidDNSProbe) || len(f.calls) != 0 {
		t.Fatalf("invalid DNS expectation error = %v", err)
	}
}

func TestLocalServiceProbeInvalidDependencies(t *testing.T) {
	f := newLocalServiceTestFixture(t)

	err := probeLocalHTTPWith(
		t.Context(), f.source, f.target, nil, f.exchange,
	)

	if !errors.Is(err, errInvalidProbeSocket) || len(f.calls) != 0 {
		t.Fatalf("missing acquisition dependency: %v", err)
	}

	err = probeLocalHTTPWith(
		t.Context(), f.source, f.target, f.acquire, nil,
	)

	if !errors.Is(err, errInvalidProbeSocket) || len(f.calls) != 0 {
		t.Fatalf("missing exchange dependency: %v", err)
	}
}
