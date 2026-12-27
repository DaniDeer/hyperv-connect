package networkprobe

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestLocalCapacityProbeAliasedSocket(t *testing.T) {
	f := newLocalCapacityTestFixture(t)

	operations := f.operations()

	operations.acquire = func(
		context.Context,
		netip.Addr,
		netip.AddrPort,
	) (net.Conn, error) {
		return f.first, nil
	}

	err := probeLocalCapacityWith(
		t.Context(), f.source, f.target, operations,
	)

	if !errors.Is(err, errInvalidProbeSocket) ||
		f.first.closed != 1 ||
		f.second.closed != 0 {
		t.Fatalf("aliased capacity socket error = %v", err)
	}
}

func TestLocalCapacityProbeInconsistentAcquisition(t *testing.T) {
	f := newLocalCapacityTestFixture(t)

	operations := f.operations()
	acquire := operations.acquire

	operations.acquire = func(
		ctx context.Context,
		source netip.Addr,
		target netip.AddrPort,
	) (net.Conn, error) {
		conn, err := acquire(ctx, source, target)

		if f.acquisitions == 2 {
			err = errors.Join(err, errLocalCapacityTestFailure)
		}

		return conn, err
	}

	err := probeLocalCapacityWith(
		t.Context(), f.source, f.target, operations,
	)

	if !errors.Is(err, errLocalCapacityTestFailure) ||
		f.first.closed != 1 ||
		f.second.closed != 1 {
		t.Fatalf("inconsistent capacity acquisition: %v", err)
	}
}

func TestLocalCapacityProbeCancelledSend(t *testing.T) {
	f := newLocalCapacityTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	operations := f.operations()

	operations.sendSecond = func(
		context.Context,
		net.Conn,
	) (uint16, error) {
		cancel()
		return 0x1234, nil
	}

	err := probeLocalCapacityWith(
		ctx, f.source, f.target, operations,
	)

	if !errors.Is(err, context.Canceled) ||
		f.first.closed != 1 ||
		f.second.closed != 1 {
		t.Fatalf("cancelled capacity send: %v", err)
	}
}

func TestLocalCapacityProbeInvalidNativeDNS(t *testing.T) {
	err := probeLocalTCPDNSCapacity(
		t.Context(),
		netip.MustParseAddr("127.0.0.1"),
		netip.MustParseAddrPort("127.0.0.1:53"),
		"invalid name",
		netip.Addr{},
	)

	if !errors.Is(err, errInvalidDNSProbe) {
		t.Fatalf("invalid capacity DNS expectation: %v", err)
	}
}

// receiveCapacityTestRequest independently prepares a response
// using the previously qualified wire-format fixtures.
func receiveCapacityTestRequest(
	conn net.Conn,
	dnsProtocol bool,
) ([]byte, error) {
	if !dnsProtocol {
		request := make([]byte, len(expectedHTTPProbeRequest))

		if _, err := io.ReadFull(conn, request); err != nil {
			return nil, err
		}

		if string(request) != expectedHTTPProbeRequest {
			return nil, errors.New("unexpected capacity HTTP request")
		}

		return []byte(validHTTPProbeResponse), nil
	}

	expected := tcpDNSProbeTestRequest()
	request := make([]byte, len(expected))

	if _, err := io.ReadFull(conn, request); err != nil {
		return nil, err
	}

	copy(expected[2:4], request[2:4])

	if !bytes.Equal(request, expected) {
		return nil, errors.New("unexpected capacity DNS request")
	}

	response := tcpDNSProbeTestResponse()

	copy(response[2:4], request[2:4])

	return response, nil
}

func respondCapacityTestRequest(conn net.Conn, dnsProtocol bool) error {
	response, err := receiveCapacityTestRequest(conn, dnsProtocol)
	if err != nil {
		return err
	}

	_, err = io.Copy(conn, bytes.NewReader(response))

	return err
}

// serveLocalCapacityTest intentionally withholds the second
// response until the first client connection is released.
func serveLocalCapacityTest(
	listener *net.TCPListener,
	dnsProtocol bool,
) (resultErr error) {
	first, err := listener.AcceptTCP()
	if err != nil {
		return err
	}

	defer func() {
		resultErr = errors.Join(resultErr, first.Close())
	}()

	if err := first.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		return err
	}

	if err := respondCapacityTestRequest(first, dnsProtocol); err != nil {
		return err
	}

	second, err := listener.AcceptTCP()
	if err != nil {
		return err
	}

	defer func() {
		resultErr = errors.Join(resultErr, second.Close())
	}()

	if err := second.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		return err
	}

	waitingResponse, err := receiveCapacityTestRequest(second, dnsProtocol)
	if err != nil {
		return err
	}

	if dnsProtocol {
		if err := respondCapacityTestRequest(first, true); err != nil {
			return err
		}
	}

	var trailing [1]byte

	n, err := first.Read(trailing[:])

	if n != 0 || !errors.Is(err, io.EOF) {
		return errors.New("first capacity connection was not released")
	}

	_, err = io.Copy(second, bytes.NewReader(waitingResponse))

	return err
}

func TestLocalCapacityProbeNativeIntegration(t *testing.T) {
	for _, tc := range []struct {
		name string
		dns  bool
	}{
		{name: "HTTP", dns: false},
		{name: "DNS", dns: true},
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

			if err := listener.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
				t.Fatal(err)
			}

			target, err := netip.ParseAddrPort(listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}

			done := make(chan error, 1)

			go func() {
				done <- serveLocalCapacityTest(listener, tc.dns)
			}()

			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()

			source := netip.MustParseAddr("127.0.0.1")
			start := time.Now()

			if tc.dns {
				err = probeLocalTCPDNSCapacity(
					ctx, source, target,
					tcpDNSProbeTestName,
					netip.MustParseAddr("192.0.2.1"),
				)
			} else {
				err = probeLocalHTTPCapacity(ctx, source, target)
			}

			if err != nil {
				t.Fatal(err)
			}

			if time.Since(start) < time.Second {
				t.Fatal("incomplete native capacity observation")
			}

			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}
