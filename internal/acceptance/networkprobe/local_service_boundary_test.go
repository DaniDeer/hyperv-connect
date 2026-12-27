package networkprobe

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestLocalServiceProbeInvalidEndpoint(t *testing.T) {
	f := newLocalServiceTestFixture(t)

	for _, source := range []netip.Addr{
		{},
		netip.MustParseAddr("::1"),
		netip.MustParseAddr("0.0.0.0"),
	} {
		err := probeLocalHTTPWith(
			t.Context(), source, f.target, f.acquire, f.exchange,
		)

		if !errors.Is(err, errInvalidProbeSocket) || len(f.calls) != 0 {
			t.Fatalf("invalid source %v: %v", source, err)
		}
	}
}

// serveLocalHTTPTest independently checks the request and
// verifies that the probe closes its owned connection.
func serveLocalHTTPTest(listener *net.TCPListener) (resultErr error) {
	conn, err := listener.AcceptTCP()
	if err != nil {
		return err
	}

	defer func() {
		resultErr = errors.Join(resultErr, conn.Close())
	}()

	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}

	request := make([]byte, len(expectedHTTPProbeRequest))

	if _, err := io.ReadFull(conn, request); err != nil {
		return err
	}

	if string(request) != expectedHTTPProbeRequest {
		return errors.New("unexpected local HTTP request")
	}

	if _, err := io.Copy(
		conn,
		strings.NewReader(validHTTPProbeResponse),
	); err != nil {
		return err
	}

	var trailing [1]byte

	n, err := conn.Read(trailing[:])

	if n != 0 || !errors.Is(err, io.EOF) {
		return errors.New("local HTTP probe did not release connection")
	}

	return nil
}

func TestLocalServiceProbeNativeTCP(t *testing.T) {
	for _, tc := range []struct {
		name  string
		serve func(*net.TCPListener) error
		probe func(context.Context, netip.Addr, netip.AddrPort) error
	}{
		{
			name:  "HTTP",
			serve: serveLocalHTTPTest,
			probe: probeLocalHTTP,
		},
		{
			name:  "DNS",
			serve: serveTCPDNSProbeTest,
			probe: func(
				ctx context.Context,
				source netip.Addr,
				target netip.AddrPort,
			) error {
				return probeLocalTCPDNS(
					ctx, source, target,
					tcpDNSProbeTestName,
					netip.MustParseAddr("192.0.2.1"),
				)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listener, err := net.ListenTCP(
				"tcp4",
				&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)},
			)
			if err != nil {
				t.Fatal(err)
			}

			closeProbeTestResource(t, listener)

			if err := listener.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
				t.Fatal(err)
			}

			target, err := netip.ParseAddrPort(
				listener.Addr().String(),
			)
			if err != nil {
				t.Fatal(err)
			}

			done := make(chan error, 1)

			go func() {
				done <- tc.serve(listener)
			}()

			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()

			err = tc.probe(
				ctx,
				netip.MustParseAddr("127.0.0.1"),
				target,
			)
			if err != nil {
				t.Fatal(err)
			}

			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func serveLocalUDPDNSTest(listener net.PacketConn) error {
	var buffer [udpProbeMaxDatagramSize]byte

	n, peer, err := listener.ReadFrom(buffer[:])
	if err != nil {
		return err
	}

	expected := tcpDNSProbeTestRequest()[2:]

	if n != len(expected) {
		return errors.New("unexpected local UDP DNS request size")
	}

	copy(expected[:2], buffer[:2])

	if !bytes.Equal(buffer[:n], expected) {
		return errors.New("unexpected local UDP DNS request")
	}

	response := tcpDNSProbeTestResponse()[2:]

	copy(response[:2], buffer[:2])

	written, err := listener.WriteTo(response, peer)
	if err != nil {
		return err
	}

	if written != len(response) {
		return io.ErrShortWrite
	}

	return nil
}

func TestLocalServiceProbeNativeUDP(t *testing.T) {
	listener := newUDPProbeListener(t)

	target, err := netip.ParseAddrPort(
		listener.LocalAddr().String(),
	)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)

	go func() {
		done <- serveLocalUDPDNSTest(listener)
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	err = probeLocalUDPDNS(
		ctx,
		netip.MustParseAddr("127.0.0.1"),
		target,
		tcpDNSProbeTestName,
		netip.MustParseAddr("192.0.2.1"),
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestLocalServiceProbeInvalidNativeDNS(t *testing.T) {
	source := netip.MustParseAddr("127.0.0.1")
	target := netip.MustParseAddrPort("127.0.0.1:53")

	for _, probe := range []func(
		context.Context,
		netip.Addr,
		netip.AddrPort,
		string,
		netip.Addr,
	) error{
		probeLocalUDPDNS,
		probeLocalTCPDNS,
	} {
		err := probe(
			t.Context(), source, target,
			"invalid name", netip.Addr{},
		)

		if !errors.Is(err, errInvalidDNSProbe) {
			t.Fatalf("invalid native DNS expectation: %v", err)
		}
	}
}
