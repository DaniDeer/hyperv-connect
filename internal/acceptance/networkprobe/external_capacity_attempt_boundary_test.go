package networkprobe

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/netip"
	"syscall"
	"testing"
	"time"
)

func TestExternalCapacityAttemptConductedRefusal(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)

	f.acquireErr = errors.Join(
		errors.Join(syscall.ECONNREFUSED),
	)

	if err := f.tcp(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestExternalCapacityAttemptParentCancellation(t *testing.T) {
	f := newExternalCapacityAttemptFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	err := observeAdditionalTCPCapacityWith(
		ctx, f.source, f.target,
		func(context.Context, netip.Addr, netip.AddrPort) (net.Conn, error) {
			cancel()
			return nil, syscall.ECONNREFUSED
		},
		20*time.Millisecond,
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("parent cancellation error = %v", err)
	}
}

func TestExternalCapacityAttemptNativeUDPTimeout(t *testing.T) {
	listener := newUDPProbeListener(t)

	target, err := netip.ParseAddrPort(listener.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}

	err = observeAdditionalUDPCapacityWith(
		t.Context(),
		netip.MustParseAddr("127.0.0.1"),
		target,
		3,
		acquireLocalUDPService,
		exchangeAdditionalUDPCapacity,
		20*time.Millisecond,
	)
	if err != nil {
		t.Fatal(err)
	}

	var request [udpProbeMaxDatagramSize]byte

	n, _, err := listener.ReadFrom(request[:])
	if err != nil {
		t.Fatal(err)
	}

	if n < dnsHeaderSize {
		t.Fatal("capacity attempt did not publish a DNS request")
	}
}

func TestExternalCapacityAttemptNativeUDPUnexpectedResponse(t *testing.T) {
	listener := newUDPProbeListener(t)

	target, err := netip.ParseAddrPort(listener.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)

	go func() {
		var request [udpProbeMaxDatagramSize]byte

		_, peer, err := listener.ReadFrom(request[:])

		if err == nil {
			_, err = listener.WriteTo([]byte{0x42}, peer)
		}

		done <- err
	}()

	err = observeAdditionalUDPCapacity(
		t.Context(),
		netip.MustParseAddr("127.0.0.1"),
		target,
		3,
	)

	if !errors.Is(err, errExternalCapacityAttemptFailed) {
		t.Fatalf("unexpected UDP response accepted: %v", err)
	}

	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestExternalCapacityAttemptNativeTCPAdmission(t *testing.T) {
	listener, err := net.ListenTCP(
		"tcp4",
		&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)},
	)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, listener)

	target, err := netip.ParseAddrPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	err = observeAdditionalTCPCapacity(
		t.Context(),
		netip.MustParseAddr("127.0.0.1"),
		target,
	)

	if !errors.Is(err, errExternalCapacityAttemptFailed) {
		t.Fatalf("unexpected native TCP admission: %v", err)
	}
}

type externalCapacityWireTestConn struct {
	net.Conn

	written   bytes.Buffer
	setupErr  error
	resetErr  error
	readErr   error
	readBytes int
}

func (c *externalCapacityWireTestConn) Write(p []byte) (int, error) {
	return c.written.Write(p)
}

func (c *externalCapacityWireTestConn) Read(p []byte) (int, error) {
	if c.readBytes > 0 {
		p[0] = 0x42
	}

	return c.readBytes, c.readErr
}

func (c *externalCapacityWireTestConn) SetDeadline(deadline time.Time) error {
	if deadline.IsZero() {
		return c.resetErr
	}

	return c.setupErr
}

func TestExternalCapacityAttemptUDPErrorProvenance(t *testing.T) {
	for _, tc := range []struct {
		name      string
		setupErr  error
		resetErr  error
		readErr   error
		readBytes int
	}{
		{
			name:     "setup_refusal",
			setupErr: syscall.ECONNREFUSED,
		},
		{
			name:     "reset_refusal",
			resetErr: syscall.ECONNREFUSED,
			readErr:  syscall.ECONNREFUSED,
		},
		{
			name:      "response_with_refusal",
			readErr:   syscall.ECONNREFUSED,
			readBytes: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := &externalCapacityWireTestConn{
				setupErr:  tc.setupErr,
				resetErr:  tc.resetErr,
				readErr:   tc.readErr,
				readBytes: tc.readBytes,
			}

			err := exchangeAdditionalUDPCapacity(
				t.Context(),
				conn,
				udpFlowDNSName,
				3,
				netip.Addr{},
			)

			if !errors.Is(err, errExternalCapacityAttemptFailed) ||
				externalCapacityRefusal(err) {
				t.Fatalf("ambiguous UDP observation accepted: %v", err)
			}
		})
	}
}
