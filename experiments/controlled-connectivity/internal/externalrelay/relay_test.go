package externalrelay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"controlled-connectivity/internal/policy"
	"controlled-connectivity/internal/relay"
)

type testExternalTransport struct {
	connect func(
		context.Context,
		netip.AddrPort,
	) (relay.Connection, error)
}

func (t testExternalTransport) ConnectTCP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.Connection, error) {
	return t.connect(ctx, destination)
}

func (t testExternalTransport) ConnectUDP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.DatagramConnection, error) {
	return nil, fmt.Errorf("UDP not supported by this transport")
}

func TestExternalRelayDeniedDestination(t *testing.T) {
	p, err := policy.New("192.0.2.10:443")
	if err != nil {
		t.Fatal(err)
	}

	destination := netip.MustParseAddrPort(
		"192.0.2.20:443",
	)

	guest := &testRelayConnection{}

	transport := testExternalTransport{
		connect: func(
			context.Context,
			netip.AddrPort,
		) (relay.Connection, error) {
			t.Fatal("transport called for denied destination")
			return nil, nil
		},
	}

	_, err = ServeRelay(
		context.Background(),
		guest,
		destination,
		p,
		transport,
	)

	if err == nil {
		t.Fatal("expected destination rejection")
	}

	if !guest.closed {
		t.Fatal("guest connection was not closed")
	}
}

func TestExternalRelayMissingTransport(t *testing.T) {
	p, err := policy.New("192.0.2.10:443")
	if err != nil {
		t.Fatal(err)
	}

	guest := &testRelayConnection{}

	_, err = ServeRelay(
		context.Background(),
		guest,
		netip.MustParseAddrPort("192.0.2.10:443"),
		p,
		nil,
	)

	if err == nil {
		t.Fatal("expected missing transport rejection")
	}

	if !guest.closed {
		t.Fatal("guest connection was not closed")
	}
}

func TestExternalRelayCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(
		context.Background(),
	)
	cancel()

	p, err := policy.New("192.0.2.10:443")
	if err != nil {
		t.Fatal(err)
	}

	guest := &testRelayConnection{}

	transport := testExternalTransport{
		connect: func(
			context.Context,
			netip.AddrPort,
		) (relay.Connection, error) {
			t.Fatal("transport called after cancellation")
			return nil, nil
		},
	}

	_, err = ServeRelay(
		ctx,
		guest,
		netip.MustParseAddrPort("192.0.2.10:443"),
		p,
		transport,
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected error: %v", err)
	}

	if !guest.closed {
		t.Fatal("guest connection was not closed")
	}
}

type testRelayConnection struct {
	relay.Connection
	closed bool
}

func (c *testRelayConnection) Close() error {
	c.closed = true
	return nil
}

func TestExternalRelayTCPTransfer(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	p, err := policy.New("192.0.2.10:443")
	if err != nil {
		t.Fatal(err)
	}

	destination := netip.MustParseAddrPort(
		"192.0.2.10:443",
	)

	listener, err := net.ListenTCP(
		"tcp4",
		&net.TCPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	dialer := net.Dialer{}

	conn, err := dialer.DialContext(
		ctx,
		"tcp4",
		listener.Addr().String(),
	)
	if err != nil {
		t.Fatal(err)
	}

	client := conn.(*net.TCPConn)
	defer client.Close()

	guest, err := listener.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	defer guest.Close()

	targetListener, err := net.ListenTCP(
		"tcp4",
		&net.TCPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer targetListener.Close()

	deadline, _ := ctx.Deadline()

	if err := client.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	if err := targetListener.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	transport := testExternalTransport{
		connect: func(
			ctx context.Context,
			requested netip.AddrPort,
		) (relay.Connection, error) {
			if requested != destination {
				return nil, &net.AddrError{
					Err:  "unexpected destination",
					Addr: requested.String(),
				}
			}

			conn, err := dialer.DialContext(
				ctx,
				"tcp4",
				targetListener.Addr().String(),
			)
			if err != nil {
				return nil, err
			}

			return conn.(*net.TCPConn), nil
		},
	}

	type outcome struct {
		result relay.Result
		err    error
	}

	relayDone := make(chan outcome, 1)

	go func() {
		result, err := ServeRelay(
			ctx,
			guest,
			destination,
			p,
			transport,
		)

		relayDone <- outcome{
			result: result,
			err:    err,
		}
	}()

	service, err := targetListener.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()

	if err := service.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	request := "external relay request"
	response := "external relay response"

	if _, err := io.WriteString(client, request); err != nil {
		t.Fatal(err)
	}

	if err := client.CloseWrite(); err != nil {
		t.Fatal(err)
	}

	received, err := io.ReadAll(service)
	if err != nil {
		t.Fatal(err)
	}

	if string(received) != request {
		t.Fatalf("unexpected request: %q", received)
	}

	if _, err := io.WriteString(service, response); err != nil {
		t.Fatal(err)
	}

	if err := service.CloseWrite(); err != nil {
		t.Fatal(err)
	}

	received, err = io.ReadAll(client)
	if err != nil {
		t.Fatal(err)
	}

	if string(received) != response {
		t.Fatalf("unexpected response: %q", received)
	}

	select {
	case completed := <-relayDone:
		if completed.err != nil {
			t.Fatal(completed.err)
		}

		if completed.result.LeftToRight != int64(len(request)) {
			t.Fatalf(
				"unexpected request byte count: %d",
				completed.result.LeftToRight,
			)
		}

		if completed.result.RightToLeft != int64(len(response)) {
			t.Fatalf(
				"unexpected response byte count: %d",
				completed.result.RightToLeft,
			)
		}

	case <-ctx.Done():
		t.Fatal("relay did not terminate:", ctx.Err())
	}
}
