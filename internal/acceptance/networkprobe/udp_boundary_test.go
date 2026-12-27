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

func TestUDPProbeResponseOwnership(t *testing.T) {
	conn := &udpProbeTestConn{
		response: []byte{4, 5, 6},
	}

	response, err := exchangeUDP(t.Context(), conn, []byte{1})
	if err != nil {
		t.Fatal(err)
	}

	response[0] = 0xff

	if conn.response[0] != 4 {
		t.Fatal("returned response aliases fixture storage")
	}
}

func TestUDPProbeResponseDataWithError(t *testing.T) {
	conn := &udpProbeTestConn{
		response: []byte{4, 5, 6},
		readErr:  syscall.ECONNREFUSED,
	}

	response, err := exchangeUDP(t.Context(), conn, []byte{1})

	if response != nil || !errors.Is(err, syscall.ECONNREFUSED) {
		t.Fatalf("partial data with read error accepted: %v", err)
	}
}

func TestUDPProbeAcquisitionInconsistentResult(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	dial := func(
		context.Context,
		string,
		netip.Addr,
		netip.AddrPort,
	) (net.Conn, error) {
		return f.conn, syscall.ECONNREFUSED
	}

	conn, err := acquireUDPSocket(
		t.Context(), f.source, f.target, dial,
	)

	if conn != nil ||
		!errors.Is(err, errUDPProbeFailed) ||
		!errors.Is(err, syscall.ECONNREFUSED) ||
		f.conn.closed != 1 {
		t.Fatalf("inconsistent acquisition: %v", err)
	}
}

func TestUDPProbeAcquisitionMissingSocket(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	dial := func(
		context.Context,
		string,
		netip.Addr,
		netip.AddrPort,
	) (net.Conn, error) {
		return nil, nil
	}

	conn, err := acquireUDPSocket(
		t.Context(), f.source, f.target, dial,
	)

	if conn != nil || !errors.Is(err, errUDPProbeFailed) {
		t.Fatalf("missing socket accepted: %v", err)
	}
}

func TestUDPProbeAcquisitionCancellation(t *testing.T) {
	f := newUDPProbeTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	dial := func(
		context.Context,
		string,
		netip.Addr,
		netip.AddrPort,
	) (net.Conn, error) {
		cancel()

		return f.conn, nil
	}

	conn, err := acquireUDPSocket(ctx, f.source, f.target, dial)

	if conn != nil ||
		!errors.Is(err, context.Canceled) ||
		f.conn.closed != 1 {
		t.Fatalf("cancelled acquisition: %v", err)
	}
}

func newUDPProbeListener(t *testing.T) net.PacketConn {
	t.Helper()

	var configuration net.ListenConfig

	listener, err := configuration.ListenPacket(
		t.Context(),
		"udp4",
		"127.0.0.1:0",
	)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, listener)

	if err := listener.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}

	return listener
}

func TestUDPProbeNativeEcho(t *testing.T) {
	listener := newUDPProbeListener(t)
	completed := make(chan error, 1)

	go func() {
		var buffer [udpProbeMaxDatagramSize]byte

		n, peer, err := listener.ReadFrom(buffer[:])
		if err == nil {
			if n != udpEchoPayloadSize {
				err = errUDPProbeFailed
			} else {
				_, err = listener.WriteTo(buffer[:n], peer)
			}
		}

		completed <- err
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	target := netip.MustParseAddrPort(listener.LocalAddr().String())
	source := netip.MustParseAddr("127.0.0.1")

	if err := probeUDPEcho(ctx, source, target); err != nil {
		t.Fatal(err)
	}

	if err := <-completed; err != nil {
		t.Fatal(err)
	}
}

func TestUDPProbeNativeOversizedDatagram(t *testing.T) {
	listener := newUDPProbeListener(t)
	completed := make(chan error, 1)

	go func() {
		var request [32]byte

		_, peer, err := listener.ReadFrom(request[:])
		if err == nil {
			response := bytes.Repeat(
				[]byte{0x42},
				udpProbeMaxDatagramSize+100,
			)

			_, err = listener.WriteTo(response, peer)
		}

		completed <- err
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	target := netip.MustParseAddrPort(listener.LocalAddr().String())
	source := netip.MustParseAddr("127.0.0.1")

	conn, err := dialProbe(ctx, "udp4", source, target)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, conn)

	response, err := exchangeUDP(ctx, conn, []byte{1})

	if response != nil || err == nil {
		t.Fatal("oversized native datagram accepted")
	}

	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("oversized datagram was not observed")
	}

	if err := <-completed; err != nil {
		t.Fatal(err)
	}
}
