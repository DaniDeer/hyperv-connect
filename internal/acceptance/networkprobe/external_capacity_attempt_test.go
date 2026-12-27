package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"syscall"
	"testing"
	"time"
)

var (
	errExternalCapacityTestFailure = errors.New("external capacity operation failed")
	errExternalCapacityTestCleanup = errors.New("external capacity cleanup failed")
)

type externalCapacityAttemptTestConn struct {
	net.Conn

	closed   int
	closeErr error
}

func (c *externalCapacityAttemptTestConn) Close() error {
	c.closed++
	return c.closeErr
}

type externalCapacityAttemptFixture struct {
	t           *testing.T
	source      netip.Addr
	target      netip.AddrPort
	conn        *externalCapacityAttemptTestConn
	acquireErr  error
	exchangeErr error
	acquired    int
	exchanged   int
}

func newExternalCapacityAttemptFixture(t *testing.T) *externalCapacityAttemptFixture {
	t.Helper()

	return &externalCapacityAttemptFixture{
		t:      t,
		source: netip.MustParseAddr("192.0.2.2"),
		target: netip.MustParseAddrPort("192.0.2.10:9000"),
		conn:   &externalCapacityAttemptTestConn{},
	}
}

func (f *externalCapacityAttemptFixture) acquire(
	ctx context.Context,
	source netip.Addr,
	target netip.AddrPort,
) (net.Conn, error) {
	f.acquired++

	if source != f.source || target != f.target {
		f.t.Error("unexpected capacity attempt endpoint")
	}

	if _, ok := ctx.Deadline(); !ok {
		f.t.Error("capacity acquisition is not bounded")
	}

	if f.acquireErr != nil {
		return nil, f.acquireErr
	}

	return f.conn, nil
}

func (f *externalCapacityAttemptFixture) exchange(
	ctx context.Context,
	conn net.Conn,
	name string,
	rcode uint8,
	address netip.Addr,
) error {
	f.exchanged++

	if conn != f.conn ||
		f.conn.closed != 0 ||
		name != "example.invalid" ||
		rcode != 3 ||
		address.IsValid() {
		f.t.Error("unexpected capacity DNS exchange")
	}

	if _, ok := ctx.Deadline(); !ok {
		f.t.Error("capacity DNS exchange is not bounded")
	}

	return f.exchangeErr
}

func (f *externalCapacityAttemptFixture) tcp(ctx context.Context) error {
	return observeAdditionalTCPCapacityWith(
		ctx, f.source, f.target, f.acquire, 20*time.Millisecond,
	)
}

func (f *externalCapacityAttemptFixture) udp(ctx context.Context) error {
	return observeAdditionalUDPCapacityWith(
		ctx, f.source, f.target, 3,
		f.acquire, f.exchange, 20*time.Millisecond,
	)
}

func TestExternalCapacityAttemptTimingContract(t *testing.T) {
	if externalCapacityAttemptTimeout != 2*time.Second {
		t.Fatal("external capacity attempt timeout changed")
	}
}

func TestExternalCapacityAttemptTCPRefusal(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)
	f.acquireErr = syscall.ECONNREFUSED

	if err := f.tcp(t.Context()); err != nil {
		t.Fatal(err)
	}

	if f.acquired != 1 || f.conn.closed != 0 {
		t.Fatal("invalid refused TCP attempt ownership")
	}
}

func TestExternalCapacityAttemptTCPTimeout(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)

	err := observeAdditionalTCPCapacityWith(
		t.Context(), f.source, f.target,
		func(ctx context.Context, _ netip.Addr, _ netip.AddrPort) (net.Conn, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
		20*time.Millisecond,
	)

	if err != nil {
		t.Fatalf("complete TCP attempt timeout: %v", err)
	}
}

func TestExternalCapacityAttemptTCPUnexpectedAdmission(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)

	err := f.tcp(t.Context())

	if !errors.Is(err, errExternalCapacityAttemptFailed) ||
		f.acquired != 1 ||
		f.conn.closed != 1 {
		t.Fatalf("unexpected TCP admission: %v", err)
	}
}

func TestExternalCapacityAttemptTCPUnrelatedFailure(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)
	f.acquireErr = errExternalCapacityTestFailure

	err := f.tcp(t.Context())

	if !errors.Is(err, errExternalCapacityAttemptFailed) ||
		!errors.Is(err, errExternalCapacityTestFailure) ||
		f.acquired != 1 {
		t.Fatalf("unrelated TCP failure: %v", err)
	}
}

func TestExternalCapacityAttemptTCPEarlyTimeout(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)
	f.acquireErr = context.DeadlineExceeded

	err := f.tcp(t.Context())

	if !errors.Is(err, errExternalCapacityAttemptFailed) ||
		f.acquired != 1 {
		t.Fatalf("early TCP timeout accepted: %v", err)
	}
}

func TestExternalCapacityAttemptTCPInconsistentAcquisition(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)

	err := observeAdditionalTCPCapacityWith(
		t.Context(), f.source, f.target,
		func(context.Context, netip.Addr, netip.AddrPort) (net.Conn, error) {
			return f.conn, syscall.ECONNREFUSED
		},
		20*time.Millisecond,
	)

	if !errors.Is(err, errExternalCapacityAttemptFailed) ||
		f.conn.closed != 1 {
		t.Fatalf("inconsistent TCP acquisition: %v", err)
	}
}

func TestExternalCapacityAttemptTCPMixedFailure(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)

	f.acquireErr = errors.Join(
		syscall.ECONNREFUSED,
		errExternalCapacityTestFailure,
	)

	err := f.tcp(t.Context())

	if !errors.Is(err, errExternalCapacityAttemptFailed) ||
		!errors.Is(err, errExternalCapacityTestFailure) {
		t.Fatalf("mixed TCP failure accepted: %v", err)
	}
}

func TestExternalCapacityAttemptUDPRefusal(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)
	f.exchangeErr = syscall.ECONNREFUSED

	if err := f.udp(t.Context()); err != nil {
		t.Fatal(err)
	}

	if f.acquired != 1 || f.exchanged != 1 || f.conn.closed != 1 {
		t.Fatal("invalid refused UDP attempt lifecycle")
	}
}

func TestExternalCapacityAttemptUDPTimeout(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)

	err := observeAdditionalUDPCapacityWith(
		t.Context(), f.source, f.target, 3, f.acquire,
		func(
			ctx context.Context,
			_ net.Conn,
			_ string,
			_ uint8,
			_ netip.Addr,
		) error {
			<-ctx.Done()
			return ctx.Err()
		},
		20*time.Millisecond,
	)

	if err != nil || f.conn.closed != 1 {
		t.Fatalf("complete UDP attempt timeout: %v", err)
	}
}

func TestExternalCapacityAttemptUDPUnexpectedAdmission(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)

	err := f.udp(t.Context())

	if !errors.Is(err, errExternalCapacityAttemptFailed) ||
		f.exchanged != 1 ||
		f.conn.closed != 1 {
		t.Fatalf("unexpected UDP admission: %v", err)
	}
}

func TestExternalCapacityAttemptUDPInvalidDNS(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)
	f.exchangeErr = errInvalidDNSProbe

	err := f.udp(t.Context())

	if !errors.Is(err, errExternalCapacityAttemptFailed) ||
		!errors.Is(err, errInvalidDNSProbe) ||
		f.conn.closed != 1 {
		t.Fatalf("invalid DNS response accepted: %v", err)
	}
}

func TestExternalCapacityAttemptUDPAcquisitionFailure(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)
	f.acquireErr = syscall.ECONNREFUSED

	err := f.udp(t.Context())

	if !errors.Is(err, errExternalCapacityAttemptFailed) ||
		f.exchanged != 0 ||
		f.conn.closed != 0 {
		t.Fatalf("UDP acquisition failure accepted: %v", err)
	}
}

func TestExternalCapacityAttemptUDPCleanupFailure(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)

	f.exchangeErr = syscall.ECONNREFUSED
	f.conn.closeErr = errExternalCapacityTestCleanup

	err := f.udp(t.Context())

	if !errors.Is(err, errExternalCapacityTestCleanup) ||
		f.conn.closed != 1 {
		t.Fatalf("UDP capacity cleanup failure: %v", err)
	}
}

func TestExternalCapacityAttemptUDPMixedFailure(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)

	f.exchangeErr = errors.Join(
		syscall.ECONNREFUSED,
		errExternalCapacityTestFailure,
	)

	err := f.udp(t.Context())

	if !errors.Is(err, errExternalCapacityAttemptFailed) ||
		!errors.Is(err, errExternalCapacityTestFailure) ||
		f.conn.closed != 1 {
		t.Fatalf("mixed UDP failure accepted: %v", err)
	}
}

func TestExternalCapacityAttemptCancelled(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := f.tcp(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled TCP attempt: %v", err)
	}

	if err := f.udp(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled UDP attempt: %v", err)
	}

	if f.acquired != 0 || f.exchanged != 0 {
		t.Fatal("cancelled attempt acquired network resources")
	}
}

func TestExternalCapacityAttemptInvalidDependencies(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)

	err := observeAdditionalTCPCapacityWith(
		t.Context(), f.source, f.target, nil, time.Second,
	)

	if !errors.Is(err, errInvalidProbeSocket) {
		t.Fatalf("missing TCP dependency: %v", err)
	}

	err = observeAdditionalUDPCapacityWith(
		t.Context(), f.source, f.target, 3,
		f.acquire, nil, time.Second,
	)

	if !errors.Is(err, errInvalidProbeSocket) || f.acquired != 0 {
		t.Fatalf("missing UDP exchange dependency: %v", err)
	}
}
