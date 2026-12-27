package networkprobe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"syscall"
	"testing"
	"time"
)

type tcpProbeTestConn struct {
	net.Conn
	closed   int
	closeErr error
}

func (conn *tcpProbeTestConn) Close() error {
	conn.closed++

	return conn.closeErr
}

type tcpProbeTestResult struct {
	conn net.Conn
	err  error
}

type tcpProbeTestFixture struct {
	t       *testing.T
	source  netip.Addr
	target  netip.AddrPort
	results []tcpProbeTestResult
	dials   int
	waits   []time.Duration
	waitErr error
}

func newTCPProbeTestFixture(t *testing.T) *tcpProbeTestFixture {
	t.Helper()

	return &tcpProbeTestFixture{
		t:      t,
		source: netip.MustParseAddr("127.0.0.1"),
		target: netip.MustParseAddrPort("127.0.0.1:8080"),
	}
}

func (f *tcpProbeTestFixture) dial(
	_ context.Context,
	network string,
	source netip.Addr,
	target netip.AddrPort,
) (net.Conn, error) {
	f.t.Helper()

	if network != "tcp4" || source != f.source || target != f.target {
		f.t.Fatal("incorrect TCP acquisition identity")
	}

	if f.dials >= len(f.results) {
		f.t.Fatal("unexpected additional TCP acquisition")
	}

	result := f.results[f.dials]
	f.dials++

	return result.conn, result.err
}

func (f *tcpProbeTestFixture) wait(
	_ context.Context,
	delay time.Duration,
) error {
	f.waits = append(f.waits, delay)

	return f.waitErr
}

func (f *tcpProbeTestFixture) open(
	ctx context.Context,
	retry bool,
) (net.Conn, error) {
	return openAuthorizedTCPWith(
		ctx, f.source, f.target, retry, f.dial, f.wait,
	)
}

func (f *tcpProbeTestFixture) probe(
	ctx context.Context,
	denied bool,
	retry bool,
) error {
	return probeTCPWith(
		ctx, f.source, f.target, denied, retry, f.dial, f.wait,
	)
}

func TestTCPProbeRetryContract(t *testing.T) {
	if tcpAdmissionMaxAttempts != 8 ||
		tcpAdmissionTimeout != 10*time.Second ||
		tcpRetryInitial != 100*time.Millisecond ||
		tcpRetryMaximum != 500*time.Millisecond {
		t.Fatal("TCP retry contract changed")
	}
}

func TestTCPProbeAuthorizedOwnership(t *testing.T) {
	f := newTCPProbeTestFixture(t)
	conn := &tcpProbeTestConn{}

	f.results = []tcpProbeTestResult{{conn: conn}}

	actual, err := f.open(t.Context(), false)

	if err != nil || actual != conn || conn.closed != 0 ||
		f.dials != 1 || len(f.waits) != 0 {
		t.Fatalf("authorized acquisition: %v", err)
	}

	if err := actual.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTCPProbeAuthorizedRelease(t *testing.T) {
	f := newTCPProbeTestFixture(t)
	conn := &tcpProbeTestConn{}

	f.results = []tcpProbeTestResult{{conn: conn}}

	err := f.probe(t.Context(), false, false)

	if err != nil || conn.closed != 1 || f.dials != 1 {
		t.Fatalf("authorized probe: closed=%d err=%v", conn.closed, err)
	}
}

func TestTCPProbeDeniedRefusal(t *testing.T) {
	f := newTCPProbeTestFixture(t)

	f.results = []tcpProbeTestResult{
		{err: fmt.Errorf("dial: %w", syscall.ECONNREFUSED)},
	}

	err := f.probe(t.Context(), true, false)

	if err != nil || f.dials != 1 || len(f.waits) != 0 {
		t.Fatalf("explicit denial: %v", err)
	}
}

func TestTCPProbeDeniedUnexpectedAdmission(t *testing.T) {
	f := newTCPProbeTestFixture(t)
	conn := &tcpProbeTestConn{}

	f.results = []tcpProbeTestResult{{conn: conn}}

	err := f.probe(t.Context(), true, false)

	if !errors.Is(err, errTCPProbeFailed) || conn.closed != 1 {
		t.Fatalf("unexpected admission: closed=%d err=%v", conn.closed, err)
	}
}

func TestTCPProbeDeniedUnexpectedErrors(t *testing.T) {
	for _, expected := range []error{
		context.DeadlineExceeded,
		context.Canceled,
		syscall.ECONNRESET,
		syscall.ENETUNREACH,
		syscall.EHOSTUNREACH,
	} {
		f := newTCPProbeTestFixture(t)
		f.results = []tcpProbeTestResult{{err: expected}}

		err := f.probe(t.Context(), true, false)

		if !errors.Is(err, expected) ||
			f.dials != 1 || len(f.waits) != 0 {
			t.Errorf("unexpected denial result for %v: %v", expected, err)
		}
	}
}

func TestTCPProbeAuthorizedWithoutRetry(t *testing.T) {
	f := newTCPProbeTestFixture(t)
	f.results = []tcpProbeTestResult{{err: syscall.ECONNREFUSED}}

	conn, err := f.open(t.Context(), false)

	if conn != nil ||
		!errors.Is(err, syscall.ECONNREFUSED) ||
		f.dials != 1 || len(f.waits) != 0 {
		t.Fatalf("unexpected retry: %v", err)
	}
}

func TestTCPProbeControlledReadmission(t *testing.T) {
	f := newTCPProbeTestFixture(t)
	conn := &tcpProbeTestConn{}

	f.results = []tcpProbeTestResult{
		{err: syscall.ECONNREFUSED},
		{err: syscall.ECONNREFUSED},
		{conn: conn},
	}

	actual, err := f.open(t.Context(), true)

	expected := []time.Duration{
		100 * time.Millisecond,
		200 * time.Millisecond,
	}

	if err != nil || actual != conn ||
		f.dials != 3 || !slices.Equal(f.waits, expected) {
		t.Fatalf("readmission: dials=%d waits=%v err=%v",
			f.dials, f.waits, err)
	}

	if err := actual.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTCPProbeRetryExhausted(t *testing.T) {
	f := newTCPProbeTestFixture(t)

	for range tcpAdmissionMaxAttempts {
		f.results = append(f.results, tcpProbeTestResult{
			err: syscall.ECONNREFUSED,
		})
	}

	conn, err := f.open(t.Context(), true)

	expected := []time.Duration{
		100 * time.Millisecond,
		200 * time.Millisecond,
		400 * time.Millisecond,
		500 * time.Millisecond,
		500 * time.Millisecond,
		500 * time.Millisecond,
		500 * time.Millisecond,
	}

	if conn != nil || !errors.Is(err, syscall.ECONNREFUSED) ||
		f.dials != tcpAdmissionMaxAttempts ||
		!slices.Equal(f.waits, expected) {
		t.Fatalf("retry exhaustion: dials=%d waits=%v err=%v",
			f.dials, f.waits, err)
	}
}

func TestTCPProbeRetryNonRefusal(t *testing.T) {
	f := newTCPProbeTestFixture(t)
	f.results = []tcpProbeTestResult{{err: syscall.ECONNRESET}}

	conn, err := f.open(t.Context(), true)

	if conn != nil ||
		!errors.Is(err, syscall.ECONNRESET) ||
		f.dials != 1 || len(f.waits) != 0 {
		t.Fatalf("unexpected non-refusal retry: %v", err)
	}
}

func TestTCPProbeRetryWaitFailure(t *testing.T) {
	f := newTCPProbeTestFixture(t)
	f.results = []tcpProbeTestResult{{err: syscall.ECONNREFUSED}}
	f.waitErr = context.Canceled

	conn, err := f.open(t.Context(), true)

	if conn != nil || !errors.Is(err, context.Canceled) ||
		f.dials != 1 || len(f.waits) != 1 {
		t.Fatalf("retry cancellation: %v", err)
	}
}

func TestTCPProbeCloseFailure(t *testing.T) {
	f := newTCPProbeTestFixture(t)

	conn := &tcpProbeTestConn{
		closeErr: errProbeSocketTestFailure,
	}

	f.results = []tcpProbeTestResult{{conn: conn}}

	err := f.probe(t.Context(), false, false)

	if !errors.Is(err, errProbeSocketTestFailure) || conn.closed != 1 {
		t.Fatalf("close failure not preserved: %v", err)
	}
}

func TestTCPProbeInvalidDeniedRetry(t *testing.T) {
	f := newTCPProbeTestFixture(t)

	err := f.probe(t.Context(), true, true)

	if !errors.Is(err, errInvalidProbeSocket) ||
		f.dials != 0 || len(f.waits) != 0 {
		t.Fatalf("invalid denied retry: %v", err)
	}
}

func TestTCPProbeCancelledBeforeAcquisition(t *testing.T) {
	f := newTCPProbeTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	conn, err := f.open(ctx, true)

	if conn != nil || !errors.Is(err, context.Canceled) ||
		f.dials != 0 || len(f.waits) != 0 {
		t.Fatalf("cancelled acquisition: %v", err)
	}
}
