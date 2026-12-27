package networkprobe

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"syscall"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func runUDPDeniedFixture(
	ctx context.Context,
	fixture *udpProbeTestFixture,
) error {
	return probeUDPDeniedWith(
		ctx,
		fixture.source,
		fixture.target,
		fixture.dial,
		bytes.NewReader([]byte{0x12, 0x34}),
	)
}

func TestUDPDeniedProbeWriteRefusal(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	f.conn.writeErr = fmt.Errorf("send: %w", syscall.ECONNREFUSED)

	err := runUDPDeniedFixture(t.Context(), f)

	if err != nil ||
		f.dials != 1 ||
		f.conn.writes != 1 ||
		f.conn.reads != 0 ||
		f.conn.closed != 1 {
		t.Fatalf("write refusal: %+v, %v", f.conn, err)
	}

	var request dns.Msg

	if err := request.Unpack(f.conn.request); err != nil {
		t.Fatal(err)
	}

	if request.Id != probeTestDNSID ||
		request.Response ||
		!request.RecursionDesired ||
		len(request.Question) != 1 {
		t.Fatal("invalid denial probe query")
	}

	question := request.Question[0]

	if question.Name != "example.invalid." ||
		question.Qtype != dns.TypeA ||
		question.Qclass != dns.ClassINET {
		t.Fatal("unexpected denial probe question")
	}
}

func TestUDPDeniedProbeReadRefusal(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	f.conn.readErr = fmt.Errorf("receive: %w", syscall.ECONNREFUSED)

	err := runUDPDeniedFixture(t.Context(), f)

	if err != nil ||
		f.conn.writes != 1 ||
		f.conn.reads != 1 ||
		f.conn.closed != 1 {
		t.Fatalf("read refusal: %+v, %v", f.conn, err)
	}
}

func TestUDPDeniedProbeUnexpectedResponse(t *testing.T) {
	for _, response := range [][]byte{
		nil,
		{0x42},
		packProbeDNSFixture(t, probeDNSFixture()),
	} {
		f := newUDPProbeTestFixture(t)
		f.conn.response = response

		err := runUDPDeniedFixture(t.Context(), f)

		if !errors.Is(err, errUDPProbeFailed) ||
			f.conn.writes != 1 ||
			f.conn.reads != 1 ||
			f.conn.closed != 1 {
			t.Errorf("unexpected response accepted: %v", err)
		}
	}
}

func TestUDPDeniedProbeUnexpectedErrors(t *testing.T) {
	for _, expected := range []error{
		context.DeadlineExceeded,
		context.Canceled,
		syscall.ECONNRESET,
		syscall.ENETUNREACH,
		syscall.EHOSTUNREACH,
		errProbeSocketTestFailure,
		errors.Join(syscall.ECONNREFUSED, context.Canceled),
		errors.Join(syscall.ECONNREFUSED, errProbeSocketTestFailure),
	} {
		f := newUDPProbeTestFixture(t)
		f.conn.readErr = expected

		err := runUDPDeniedFixture(t.Context(), f)

		if !errors.Is(err, expected) ||
			f.conn.writes != 1 ||
			f.conn.reads != 1 ||
			f.conn.closed != 1 {
			t.Errorf("unexpected error %v became %v", expected, err)
		}
	}
}

func TestUDPDeniedProbeResponseWithRefusal(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	f.conn.response = []byte{0x42}
	f.conn.readErr = syscall.ECONNREFUSED

	err := runUDPDeniedFixture(t.Context(), f)

	if err == nil || f.conn.closed != 1 {
		t.Fatalf("inconsistent read result accepted: %v", err)
	}
}

func TestUDPDeniedProbePartialWrite(t *testing.T) {
	f := newUDPProbeTestFixture(t)
	f.conn.partialWrite = true

	err := runUDPDeniedFixture(t.Context(), f)

	if err == nil ||
		f.conn.writes != 1 ||
		f.conn.reads != 0 ||
		f.conn.closed != 1 {
		t.Fatalf("partial write accepted: %v", err)
	}
}

func TestUDPDeniedProbeAcquisitionRefusal(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	dial := func(
		context.Context,
		string,
		netip.Addr,
		netip.AddrPort,
	) (net.Conn, error) {
		return nil, syscall.ECONNREFUSED
	}

	err := probeUDPDeniedWith(
		t.Context(),
		f.source,
		f.target,
		dial,
		bytes.NewReader([]byte{0x12, 0x34}),
	)

	if !errors.Is(err, syscall.ECONNREFUSED) {
		t.Fatalf("acquisition refusal accepted as evidence: %v", err)
	}
}

type udpDeniedDeadlineTestConn struct {
	*udpProbeTestConn
	setupErr error
	resetErr error
}

func (conn *udpDeniedDeadlineTestConn) SetDeadline(value time.Time) error {
	if value.IsZero() {
		return conn.resetErr
	}

	return conn.setupErr
}

func TestUDPDeniedProbeDeadlineSetupRefusal(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	conn := &udpDeniedDeadlineTestConn{
		udpProbeTestConn: f.conn,
		setupErr:         syscall.ECONNREFUSED,
	}

	dial := func(
		context.Context,
		string,
		netip.Addr,
		netip.AddrPort,
	) (net.Conn, error) {
		return conn, nil
	}

	err := probeUDPDeniedWith(
		t.Context(),
		f.source,
		f.target,
		dial,
		bytes.NewReader([]byte{0x12, 0x34}),
	)

	if !errors.Is(err, syscall.ECONNREFUSED) ||
		f.conn.writes != 0 ||
		f.conn.reads != 0 ||
		f.conn.closed != 1 {
		t.Fatalf("deadline setup refusal accepted: %v", err)
	}
}

func TestUDPDeniedProbeDeadlineResetFailure(t *testing.T) {
	f := newUDPProbeTestFixture(t)
	f.conn.writeErr = syscall.ECONNREFUSED

	conn := &udpDeniedDeadlineTestConn{
		udpProbeTestConn: f.conn,
		resetErr:         errProbeSocketTestFailure,
	}

	dial := func(
		context.Context,
		string,
		netip.Addr,
		netip.AddrPort,
	) (net.Conn, error) {
		return conn, nil
	}

	err := probeUDPDeniedWith(
		t.Context(),
		f.source,
		f.target,
		dial,
		bytes.NewReader([]byte{0x12, 0x34}),
	)

	if !errors.Is(err, errProbeSocketTestFailure) ||
		f.conn.writes != 1 ||
		f.conn.reads != 0 ||
		f.conn.closed != 1 {
		t.Fatalf("deadline reset failure accepted: %v", err)
	}
}

func TestUDPDeniedProbeCloseFailure(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	f.conn.readErr = syscall.ECONNREFUSED
	f.conn.closeErr = errProbeSocketTestFailure

	err := runUDPDeniedFixture(t.Context(), f)

	if !errors.Is(err, errProbeSocketTestFailure) ||
		f.conn.closed != 1 {
		t.Fatalf("cleanup failure accepted: %v", err)
	}
}

func TestUDPDeniedProbeInsufficientEntropy(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	err := probeUDPDeniedWith(
		t.Context(),
		f.source,
		f.target,
		f.dial,
		bytes.NewReader([]byte{1}),
	)

	if !errors.Is(err, errInvalidDNSProbe) || f.dials != 0 {
		t.Fatalf("insufficient entropy: %v", err)
	}
}

func TestUDPDeniedProbeCancelled(t *testing.T) {
	f := newUDPProbeTestFixture(t)
	entropy := bytes.NewReader([]byte{0x12, 0x34})

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := probeUDPDeniedWith(
		ctx,
		f.source,
		f.target,
		f.dial,
		entropy,
	)

	if !errors.Is(err, context.Canceled) ||
		f.dials != 0 || entropy.Len() != 2 {
		t.Fatalf("cancelled UDP rejection probe: %v", err)
	}
}

func TestUDPDeniedProbeInvalidDependencies(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	err := probeUDPDeniedWith(
		t.Context(),
		f.source,
		f.target,
		nil,
		nil,
	)

	if !errors.Is(err, errInvalidProbeSocket) || f.dials != 0 {
		t.Fatalf("invalid dependencies: %v", err)
	}
}
