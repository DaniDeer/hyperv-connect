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

func TestTCPProbeNativeAdmission(t *testing.T) {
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

	conn, err := openAuthorizedTCP(
		t.Context(), source, target, false,
	)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, conn)

	if local := netip.MustParseAddrPort(conn.LocalAddr().String()); local.Addr() != source {
		t.Fatal("native acquisition lost source identity")
	}

	if err := probeTCP(
		t.Context(), source, target, false, false,
	); err != nil {
		t.Fatal(err)
	}
}

func TestTCPProbeRetryParentDeadline(t *testing.T) {
	f := newTCPProbeTestFixture(t)

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	deadline, _ := ctx.Deadline()
	dials := 0
	conn := &tcpProbeTestConn{}

	dial := func(
		actual context.Context,
		_ string,
		_ netip.Addr,
		_ netip.AddrPort,
	) (net.Conn, error) {
		dials++

		effective, ok := actual.Deadline()
		if !ok || !effective.Equal(deadline) {
			t.Fatal("parent acquisition deadline changed")
		}

		if dials == 1 {
			return nil, syscall.ECONNREFUSED
		}

		return conn, nil
	}

	wait := func(actual context.Context, _ time.Duration) error {
		effective, ok := actual.Deadline()
		if !ok || !effective.Equal(deadline) {
			t.Fatal("parent retry deadline changed")
		}

		return nil
	}

	actual, err := openAuthorizedTCPWith(
		ctx, f.source, f.target, true, dial, wait,
	)

	if err != nil || actual != conn || dials != 2 {
		t.Fatalf("parent deadline: dials=%d err=%v", dials, err)
	}

	if err := actual.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTCPProbeInconsistentAcquisition(t *testing.T) {
	f := newTCPProbeTestFixture(t)
	conn := &tcpProbeTestConn{}

	f.results = []tcpProbeTestResult{
		{conn: conn, err: syscall.ECONNREFUSED},
	}

	err := f.probe(t.Context(), true, false)

	if !errors.Is(err, errTCPProbeFailed) ||
		!errors.Is(err, syscall.ECONNREFUSED) ||
		conn.closed != 1 {
		t.Fatalf("inconsistent acquisition: closed=%d err=%v",
			conn.closed, err)
	}
}

func TestTCPProbeMissingAcquiredSocket(t *testing.T) {
	f := newTCPProbeTestFixture(t)
	f.results = []tcpProbeTestResult{{}}

	conn, err := f.open(t.Context(), true)

	if conn != nil || !errors.Is(err, errTCPProbeFailed) ||
		f.dials != 1 || len(f.waits) != 0 {
		t.Fatalf("missing socket result: %v", err)
	}
}

func TestTCPProbeCancellationAfterAcquisition(t *testing.T) {
	f := newTCPProbeTestFixture(t)
	conn := &tcpProbeTestConn{}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	dial := func(
		context.Context,
		string,
		netip.Addr,
		netip.AddrPort,
	) (net.Conn, error) {
		cancel()

		return conn, nil
	}

	actual, err := openAuthorizedTCPWith(
		ctx, f.source, f.target, true, dial, f.wait,
	)

	if actual != nil || !errors.Is(err, context.Canceled) ||
		conn.closed != 1 || len(f.waits) != 0 {
		t.Fatalf("cancelled acquisition: closed=%d err=%v",
			conn.closed, err)
	}
}

func TestTCPProbeDeniedCombinedCancellation(t *testing.T) {
	f := newTCPProbeTestFixture(t)

	f.results = []tcpProbeTestResult{
		{
			err: errors.Join(
				syscall.ECONNREFUSED,
				context.Canceled,
			),
		},
	}

	if err := f.probe(
		t.Context(), true, false,
	); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled refusal accepted: %v", err)
	}
}

func TestTCPProbeRetryWaitCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := waitTCPRetry(
		ctx, tcpRetryInitial,
	); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled retry wait: %v", err)
	}
}

func TestTCPProbeRetryWaitSuccess(t *testing.T) {
	if err := waitTCPRetry(t.Context(), time.Millisecond); err != nil {
		t.Fatal(err)
	}
}
