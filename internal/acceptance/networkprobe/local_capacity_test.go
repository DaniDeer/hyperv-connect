package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"
)

var (
	errLocalCapacityTestFailure = errors.New("local capacity operation failed")
	errLocalCapacityTestCleanup = errors.New("local capacity cleanup failed")
)

type localCapacityTestConn struct {
	net.Conn

	name    string
	fixture *localCapacityTestFixture
	closed  int
}

func (c *localCapacityTestConn) Close() error {
	c.closed++

	err := c.fixture.step("close_" + c.name)

	if c.fixture.cleanupFailure == c.name {
		return errors.Join(err, errLocalCapacityTestCleanup)
	}

	return err
}

type localCapacityTestFixture struct {
	t              *testing.T
	source         netip.Addr
	target         netip.AddrPort
	first          *localCapacityTestConn
	second         *localCapacityTestConn
	calls          []string
	acquisitions   int
	failAt         string
	cleanupFailure string
}

func newLocalCapacityTestFixture(t *testing.T) *localCapacityTestFixture {
	t.Helper()

	f := &localCapacityTestFixture{
		t:      t,
		source: netip.MustParseAddr("192.0.2.2"),
		target: netip.MustParseAddrPort("192.0.2.1:8080"),
	}

	f.first = &localCapacityTestConn{name: "first", fixture: f}
	f.second = &localCapacityTestConn{name: "second", fixture: f}

	return f
}

func (f *localCapacityTestFixture) step(name string) error {
	f.calls = append(f.calls, name)

	if f.failAt == name {
		return errLocalCapacityTestFailure
	}

	return nil
}

func (f *localCapacityTestFixture) acquire(
	_ context.Context,
	source netip.Addr,
	target netip.AddrPort,
) (net.Conn, error) {
	if source != f.source || target != f.target {
		f.t.Error("unexpected capacity endpoint")
	}

	f.acquisitions++

	var conn *localCapacityTestConn

	switch f.acquisitions {
	case 1:
		conn = f.first
	case 2:
		conn = f.second
	default:
		f.t.Error("unexpected additional capacity acquisition")
		return nil, errLocalCapacityTestFailure
	}

	if err := f.step("acquire_" + conn.name); err != nil {
		return nil, err
	}

	return conn, nil
}

func (f *localCapacityTestFixture) checkSocket(
	conn net.Conn,
	expected *localCapacityTestConn,
) {
	if conn != expected || expected.closed != 0 {
		f.t.Error("unexpected or closed capacity socket")
	}
}

func (f *localCapacityTestFixture) operations() localCapacityOperations[uint16] {
	return localCapacityOperations[uint16]{
		acquire: f.acquire,

		exchangeFirst: func(_ context.Context, conn net.Conn) error {
			f.checkSocket(conn, f.first)
			return f.step("exchange_first")
		},

		sendSecond: func(ctx context.Context, conn net.Conn) (uint16, error) {
			f.checkSocket(conn, f.second)

			if f.first.closed != 0 {
				f.t.Error("first socket released before second request")
			}

			deadline, ok := ctx.Deadline()

			if !ok || time.Until(deadline) > 2*time.Second {
				f.t.Error("second request lifetime not bounded")
			}

			return 0x1234, f.step("send_second")
		},

		observeSecond: func(_ context.Context, conn net.Conn) error {
			f.checkSocket(conn, f.second)

			if f.first.closed != 0 {
				f.t.Error("first socket released before observation")
			}

			return f.step("observe_second")
		},

		verifyFirst: func(_ context.Context, conn net.Conn) error {
			f.checkSocket(conn, f.first)

			if f.second.closed != 0 {
				f.t.Error("second socket closed during verification")
			}

			return f.step("verify_first")
		},

		receiveSecond: func(
			_ context.Context,
			conn net.Conn,
			transaction uint16,
		) error {
			f.checkSocket(conn, f.second)

			if f.first.closed != 1 || transaction != 0x1234 {
				f.t.Error("invalid capacity release or response correlation")
			}

			return f.step("receive_second")
		},
	}
}

func (f *localCapacityTestFixture) run(ctx context.Context) error {
	return probeLocalCapacityWith(
		ctx, f.source, f.target, f.operations(),
	)
}

func TestLocalCapacityProbeTimingContract(t *testing.T) {
	if localCapacitySendTimeout != 2*time.Second {
		t.Fatal("local capacity send timeout changed")
	}
}

func TestLocalCapacityProbeValidDNSSequence(t *testing.T) {
	f := newLocalCapacityTestFixture(t)

	if err := f.run(t.Context()); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"acquire_first", "exchange_first",
		"acquire_second", "send_second",
		"observe_second", "verify_first",
		"close_first", "receive_second", "close_second",
	}

	if !slices.Equal(f.calls, want) ||
		f.first.closed != 1 ||
		f.second.closed != 1 {
		t.Fatalf("capacity sequence = %v", f.calls)
	}
}

func TestLocalCapacityProbeValidHTTPSequence(t *testing.T) {
	f := newLocalCapacityTestFixture(t)

	operations := f.operations()
	operations.verifyFirst = nil

	err := probeLocalCapacityWith(
		t.Context(), f.source, f.target, operations,
	)

	want := []string{
		"acquire_first", "exchange_first",
		"acquire_second", "send_second",
		"observe_second", "close_first",
		"receive_second", "close_second",
	}

	if err != nil || !slices.Equal(f.calls, want) {
		t.Fatalf("HTTP capacity sequence = %v, error = %v", f.calls, err)
	}

	if f.first.closed != 1 || f.second.closed != 1 {
		t.Fatal("HTTP capacity socket ownership not released")
	}
}

func TestLocalCapacityProbeFailureStages(t *testing.T) {
	for _, tc := range []struct {
		stage string
		want  []string
	}{
		{
			"acquire_first",
			[]string{"acquire_first"},
		},
		{
			"exchange_first",
			[]string{"acquire_first", "exchange_first", "close_first"},
		},
		{
			"acquire_second",
			[]string{"acquire_first", "exchange_first",
				"acquire_second", "close_first"},
		},
		{
			"send_second",
			[]string{"acquire_first", "exchange_first",
				"acquire_second", "send_second",
				"close_second", "close_first"},
		},
		{
			"observe_second",
			[]string{"acquire_first", "exchange_first",
				"acquire_second", "send_second", "observe_second",
				"close_second", "close_first"},
		},
		{
			"verify_first",
			[]string{"acquire_first", "exchange_first",
				"acquire_second", "send_second", "observe_second",
				"verify_first", "close_second", "close_first"},
		},
		{
			"close_first",
			[]string{"acquire_first", "exchange_first",
				"acquire_second", "send_second", "observe_second",
				"verify_first", "close_first", "close_second"},
		},
		{
			"receive_second",
			[]string{"acquire_first", "exchange_first",
				"acquire_second", "send_second", "observe_second",
				"verify_first", "close_first", "receive_second",
				"close_second"},
		},
		{
			"close_second",
			[]string{"acquire_first", "exchange_first",
				"acquire_second", "send_second", "observe_second",
				"verify_first", "close_first", "receive_second",
				"close_second"},
		},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			f := newLocalCapacityTestFixture(t)
			f.failAt = tc.stage

			err := f.run(t.Context())

			if !errors.Is(err, errLocalCapacityTestFailure) ||
				!slices.Equal(f.calls, tc.want) ||
				f.first.closed > 1 ||
				f.second.closed > 1 {
				t.Fatalf("failure at %s: %v, error = %v",
					tc.stage, f.calls, err)
			}
		})
	}
}

func TestLocalCapacityProbeCleanupFailure(t *testing.T) {
	f := newLocalCapacityTestFixture(t)

	f.failAt = "send_second"
	f.cleanupFailure = "second"

	err := f.run(t.Context())

	if !errors.Is(err, errLocalCapacityTestFailure) ||
		!errors.Is(err, errLocalCapacityTestCleanup) ||
		f.first.closed != 1 ||
		f.second.closed != 1 {
		t.Fatalf("combined capacity failure = %v", err)
	}
}

func TestLocalCapacityProbeCancelledBeforeStart(t *testing.T) {
	f := newLocalCapacityTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := f.run(ctx)

	if !errors.Is(err, context.Canceled) || len(f.calls) != 0 {
		t.Fatalf("cancelled capacity operation: %v", err)
	}
}

func TestLocalCapacityProbeCancellationAfterObservation(t *testing.T) {
	f := newLocalCapacityTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	operations := f.operations()

	observe := operations.observeSecond

	operations.observeSecond = func(ctx context.Context, conn net.Conn) error {
		err := observe(ctx, conn)
		cancel()

		return err
	}

	err := probeLocalCapacityWith(
		ctx, f.source, f.target, operations,
	)

	want := []string{
		"acquire_first", "exchange_first",
		"acquire_second", "send_second", "observe_second",
		"close_second", "close_first",
	}

	if !errors.Is(err, context.Canceled) ||
		!slices.Equal(f.calls, want) {
		t.Fatalf("cancelled capacity sequence = %v, error = %v", f.calls, err)
	}
}

func TestLocalCapacityProbeInvalidDependencies(t *testing.T) {
	f := newLocalCapacityTestFixture(t)

	operations := f.operations()
	operations.receiveSecond = nil

	err := probeLocalCapacityWith(
		t.Context(), f.source, f.target, operations,
	)

	if !errors.Is(err, errInvalidProbeSocket) || len(f.calls) != 0 {
		t.Fatalf("invalid capacity dependencies: %v", err)
	}
}
